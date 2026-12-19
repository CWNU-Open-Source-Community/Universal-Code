package application_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/pricing"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestGeneratedModelCostUsesSourceIdentityAndKeepsUnknownCharge(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "generated-cost.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := t.Context()
	_, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
		Goal: "generated summary monetary identity", Profile: "code", ModelRoute: "usage-test/model",
		Budget: domain.Budget{MaxTurns: 3, MaxCostUSD: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewRunService(st).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	importSupervisorPriceSnapshot(t, ctx, st)
	service := application.NewMonetaryBudgetService(st)
	request := llm.ChatRequest{MaxTokens: 32, Messages: []llm.Message{{Role: "user", Content: "history"}}}
	ordinary := llm.ModelAttempt{Number: 1, Provider: "usage-test", Model: "model"}
	first := ordinary
	first.Purpose, first.CompactionSourceSHA256 = llm.ModelPurposeContextCompaction, strings.Repeat("a", 64)
	second := first
	second.CompactionSourceSHA256 = strings.Repeat("b", 64)
	for _, attempt := range []llm.ModelAttempt{ordinary, first} {
		if _, err := service.ReserveModelCall(ctx, run, domain.MonetaryScopeRoot, attempt, request); err != nil {
			t.Fatal(err)
		}
		if _, err := service.SettleModelCall(ctx, run.ID, domain.MonetaryScopeRoot, attempt, llm.Usage{InputTokens: 2, OutputTokens: 3, TotalTokens: 5}, 0); err != nil {
			t.Fatal(err)
		}
	}
	before, err := service.Usage(ctx, run.ID)
	if err != nil || before.SettledMicros != 16 {
		t.Fatalf("ordinary and auxiliary attempt 1 collided: %+v %v", before, err)
	}
	reserved, err := service.ReserveModelCall(ctx, run, domain.MonetaryScopeRoot, second, request)
	if err != nil {
		t.Fatal(err)
	}
	ceiling := reserved.ReservedMicros - before.ReservedMicros
	after, err := service.SettleUnknownModelCall(ctx, run.ID, domain.MonetaryScopeRoot, second)
	if err != nil || ceiling <= 0 || after.SettledMicros != before.SettledMicros+ceiling {
		t.Fatalf("unknown generation response was treated as free or reused an old source: before=%+v after=%+v ceiling=%d err=%v", before, after, ceiling, err)
	}
	replay, err := service.SettleUnknownModelCall(ctx, run.ID, domain.MonetaryScopeRoot, second)
	if err != nil || replay.SettledMicros != after.SettledMicros {
		t.Fatalf("settlement replay double-charged: %+v %v", replay, err)
	}
}

func importSupervisorPriceSnapshot(t *testing.T, ctx context.Context,
	st *store.SQLiteStore,
) pricing.Snapshot {
	t.Helper()
	now := time.Now().UTC()
	snapshot := pricing.Snapshot{
		ProtocolVersion: pricing.ProtocolVersion, ID: "supervisor-test-price-table",
		Source: pricing.SourceOperatorImport, Currency: pricing.CurrencyUSD,
		ImportedBy: "application_test", ImportedAt: now,
		ValidFrom: now.Add(-time.Minute), ValidUntil: now.Add(time.Hour),
		Entries: []pricing.Entry{{
			Provider: "usage-test", Model: "model",
			InputPerMillionMicros: 1000000, OutputPerMillionMicros: 2000000,
		}},
	}
	snapshot.Fingerprint = pricing.Fingerprint(snapshot)
	if err := snapshot.Validate(); err != nil {
		t.Fatalf("price snapshot fixture is invalid: %v", err)
	}
	stored, replayed, err := st.ImportPriceSnapshot(ctx, snapshot)
	if err != nil || replayed || stored.ID != snapshot.ID {
		t.Fatalf("price snapshot import failed: stored=%#v replayed=%t err=%v",
			stored, replayed, err)
	}
	return stored
}

func TestAgentRunnerReservesAndSettlesMonetaryBudget(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "universal-code.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	service := application.NewRunService(st)
	_, run, err := service.Create(ctx, application.CreateRunRequest{
		Goal: "monetary budget", Profile: "code", ModelRoute: "usage-test/model",
		// Reserve the complete tool schemas as well as the reply window. This
		// settlement fixture has room for that conservative prompt allowance;
		// actual usage remains 8 micro-USD, irrespective of catalog size.
		Budget: domain.Budget{MaxTurns: 3, MaxCostUSD: 0.1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	importSupervisorPriceSnapshot(t, ctx, st)
	provider := &fixedUsageProvider{}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	// This fixture returns three output tokens. Reserve an explicit small
	// response window so the test measures ledger settlement, independent of
	// the production tool-argument output allowance and prompt length.
	window := llm.DefaultContextWindow()
	window.DefaultOutputTokens, window.MaxOutputTokens = 256, 512
	if err := router.SetContextWindow(llm.ModelRef{Provider: provider.Name(), Model: "model"}, window); err != nil {
		t.Fatal(err)
	}
	supervisor := application.NewAgentRunner(st, router,
		policy.NewDefaultChecker()).WithMonetaryBudget(
		application.NewMonetaryBudgetService(st))
	result, err := supervisor.Step(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Checkpoint.InputTokens != 2 || result.Checkpoint.OutputTokens != 3 {
		t.Fatalf("unexpected model usage: %#v", result.Checkpoint)
	}
	usage, err := st.GetMonetaryUsage(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 2 input tokens at 1.00 USD/M and 3 output tokens at 2.00 USD/M settle to
	// 8 micro-USD. The unused reserve portion is released, so no exposure stays
	// open and the remaining headroom excludes the already spent 8 micro-USD.
	if !usage.Tracked || usage.CapMicros != 100000 ||
		usage.SettledMicros != 8 ||
		usage.ReservedMicros != usage.SettledMicros+usage.ReleasedMicros ||
		usage.RemainingMicros != 99992 {
		t.Fatalf("monetary ledger did not settle the root call: %#v", usage)
	}
}

func TestAgentRunnerMonetaryBudgetFailsClosedWithoutPriceEntry(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "universal-code.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	service := application.NewRunService(st)
	_, run, err := service.Create(ctx, application.CreateRunRequest{
		Goal: "monetary fail closed", Profile: "code", ModelRoute: "usage-test/model",
		Budget: domain.Budget{MaxTurns: 3, MaxCostUSD: 0.01},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	provider := &fixedUsageProvider{}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	supervisor := application.NewAgentRunner(st, router,
		policy.NewDefaultChecker()).WithMonetaryBudget(
		application.NewMonetaryBudgetService(st))
	_, err = supervisor.Step(ctx, run.ID)
	if apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
		t.Fatalf("budgeted run without a price snapshot did not fail closed: code=%s err=%v",
			apperror.CodeOf(err), err)
	}
}

func TestMonetaryReservationIncludesCompleteToolSchema(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "tool-price.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, run, err := application.NewRunService(st).Create(t.Context(), application.CreateRunRequest{
		Goal: "price the complete advertised tool", Profile: "code", ModelRoute: "usage-test/model",
		Budget: domain.Budget{MaxTurns: 3, MaxCostUSD: 0.001},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewRunService(st).Start(t.Context(), run.ID); err != nil {
		t.Fatal(err)
	}
	importSupervisorPriceSnapshot(t, t.Context(), st)
	_, err = application.NewMonetaryBudgetService(st).ReserveModelCall(t.Context(), run, domain.MonetaryScopeRoot,
		llm.ModelAttempt{Number: 1, Provider: "usage-test", Model: "model"},
		llm.ChatRequest{MaxTokens: 32, Messages: []llm.Message{{Role: "user", Content: "read the file"}},
			Tools: []llm.ToolSpec{{Name: "workspace_read", Description: strings.Repeat("bounded file reader schema documentation ", 100)}}})
	if apperror.CodeOf(err) != apperror.CodeResourceExhausted {
		t.Fatalf("complete tool schema did not constrain the monetary allowance: %v", err)
	}
}

func TestModelBudgetReservesIndependentCacheRounding(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "rounded-cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Now().UTC()
	rate := int64(1)
	snap := pricing.Snapshot{
		ProtocolVersion: pricing.ProtocolVersion, ID: "rounded-cache", Source: pricing.SourceOperatorImport, Currency: pricing.CurrencyUSD, ImportedBy: "test", ImportedAt: now,
		ValidFrom: now.Add(-time.Minute), ValidUntil: now.Add(time.Hour),
		Entries: []pricing.Entry{{Provider: "usage-test", Model: "model", InputPerMillionMicros: rate, CacheReadPerMillionMicros: &rate}},
	}
	snap.Fingerprint = pricing.Fingerprint(snap)
	if _, _, err := st.ImportPriceSnapshot(ctx, snap); err != nil {
		t.Fatal(err)
	}

	rs := application.NewRunService(st)
	budget := application.NewMonetaryBudgetService(st)
	a := llm.ModelAttempt{Number: 1, Provider: "usage-test", Model: "model"}
	req := llm.ChatRequest{MaxTokens: 1, Messages: []llm.Message{{Role: "user", Content: "hi"}}}
	for _, limit := range []int64{1, 2} {
		_, run, err := rs.Create(ctx, application.CreateRunRequest{Goal: "reserve mixed input", Profile: "code", ModelRoute: "usage-test/model", Budget: domain.Budget{MaxTurns: 3, MaxCostUSD: float64(limit) / 1_000_000}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rs.Start(ctx, run.ID); err != nil {
			t.Fatal(err)
		}
		reserved, err := budget.ReserveModelCall(ctx, run, domain.MonetaryScopeRoot, a, req)
		if limit == 1 {
			if apperror.CodeOf(err) != apperror.CodeResourceExhausted {
				t.Fatalf("one-micro budget admitted a two-micro call: %v", err)
			}
			continue
		}
		if err != nil || reserved.ReservedMicros != 2 {
			t.Fatalf("reservation %+v, %v", reserved, err)
		}
		settled, err := budget.SettleModelCall(ctx, run.ID, domain.MonetaryScopeRoot, a, llm.Usage{InputTokens: 2, TotalTokens: 2, CacheReadTokens: 1, CacheUsageReported: true}, 0)
		// ReservedMicros is cumulative. With no unused reserve to release,
		// both micros should now be settled rather than outstanding.
		if err != nil || settled.CapMicros != 2 || settled.ReservedMicros != 2 ||
			settled.SettledMicros != 2 || settled.ReleasedMicros != 0 || settled.RemainingMicros != 0 {
			t.Fatalf("settlement %+v, %v", settled, err)
		}
	}
}
