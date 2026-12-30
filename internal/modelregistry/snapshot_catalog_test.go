package modelregistry

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestSnapshotHarnessFallbackKeepsFirstOccurrenceAndBuildsLazily(t *testing.T) {
	values := make([]HarnessAvailability, 16)
	for i := range values {
		values[i] = HarnessAvailability{Model: fmt.Sprintf("model-%d", i), ProtocolVersion: fmt.Sprint(i)}
	}
	values[15].Model = values[0].Model
	fallback := snapshotHarnessFallback{values: values, remaining: len(values)}
	if got, ok := fallback.lookup(values[0].Model); !ok || got != values[0] || fallback.byModel != nil {
		t.Fatalf("first lookup should preserve first occurrence without allocating an index: %#v", got)
	}
	if _, ok := fallback.lookup("missing"); ok || fallback.byModel != nil {
		t.Fatal("miss before comparison budget is exhausted should not build an index")
	}
	if got, ok := fallback.lookup(values[0].Model); !ok || got != values[0] || fallback.byModel == nil {
		t.Fatalf("indexed lookup should retain first duplicate: %#v", got)
	}
	if _, ok := fallback.lookup("missing"); ok {
		t.Fatal("indexed miss should stay a miss")
	}
	for n := 0; n <= 8; n++ {
		tiny := snapshotHarnessFallback{values: values[:n], remaining: n}
		for i := 0; i < 100; i++ {
			if _, ok := tiny.lookup("missing"); ok || tiny.byModel != nil {
				t.Fatalf("small fallback length %d allocated an index or matched a missing name", n)
			}
		}
	}
}

func TestSnapshotHarnessFallbackMatchesLinearReference(t *testing.T) {
	rng := rand.New(rand.NewSource(30122026))
	for trial := 0; trial < 600; trial++ {
		harnesses := make([]HarnessAvailability, rng.Intn(135))
		for i := range harnesses {
			harnesses[i].Model = fmt.Sprint(rng.Intn(45))
			harnesses[i].ProtocolVersion = fmt.Sprint(i)
		}
		fallback := snapshotHarnessFallback{values: harnesses, remaining: len(harnesses)}
		for query := 0; query < 190; query++ {
			model := fmt.Sprint(rng.Intn(70))
			want, wantOK := harnessForModel(harnesses, model)
			got, gotOK := fallback.lookup(model)
			if got != want || gotOK != wantOK {
				t.Fatalf("trial %d query %d: indexed differs from original linear first-match lookup", trial, query)
			}
		}
	}
}

// referenceHarnessProjection uses the original linear membership lookup and
// fresh local router descriptions. It specifies the changed part of Snapshot
// without duplicating all the unrelated field and route projection code.
func referenceHarnessProjection(r *Registry, provider ProviderAvailability) []HarnessAvailability {
	result := make([]HarnessAvailability, 0, len(provider.Models))
	for _, model := range provider.Models {
		profile, err := r.router.HarnessProfile(llm.ModelRef{Provider: provider.Name, Model: model})
		if err == nil {
			result = append(result, harnessAvailability(model, profile))
		} else if fallback, ok := harnessForModel(provider.Harnesses, model); ok {
			result = append(result, fallback)
		}
	}
	for i := range result {
		if status, ok := r.qualificationStatuses[provider.Name+"."+result[i].Model]; ok {
			result[i].LatestQualificationStatus = status.Status
			result[i].QualificationCheckedAt = status.CheckedAt
			result[i].QualificationSource = normalizeQualificationStatusSource(status.Source)
		} else if provider.Status == ProviderNotConfigured {
			result[i].LatestQualificationStatus = QualificationStatusNotConfigured
			result[i].QualificationSource = qualificationStatusSourceAvailability
		}
	}
	return result
}

func TestCatalogSnapshotPreservesFallbackProjection(t *testing.T) {
	rng := rand.New(rand.NewSource(30122026))
	r := snapshotCatalogFixture(1, 1, false)
	provider := &r.providers[0]
	for trial := 0; trial < 2200; trial++ {
		provider.Models = make([]string, rng.Intn(130))
		provider.Harnesses = make([]HarnessAvailability, rng.Intn(132))
		if trial%3 == 0 {
			provider.Name = "mock"
			provider.Status = ProviderAvailable
		} else {
			provider.Name = "metadata-fixture-00"
			provider.Status = ProviderNotConfigured
		}
		for i := range provider.Models {
			provider.Models[i] = fmt.Sprintf("id-%02d", rng.Intn(75))
		}
		for i := range provider.Harnesses {
			provider.Harnesses[i] = HarnessAvailability{
				Model:             fmt.Sprintf("id-%02d", rng.Intn(48)),
				TransportProtocol: fmt.Sprint(i),
				RootEligible:      i%3 == 0,
			}
		}
		if trial%4 == 0 {
			r.qualificationStatuses[provider.Name+".id-02"] = persistedQualificationStatus{
				Source: "fixture", Status: "fixture", CheckedAt: "2026-01-01",
			}
		}
		want := referenceHarnessProjection(r, *provider)
		got := r.Snapshot().Providers[0]
		if !reflect.DeepEqual(got.Harnesses, want) || !reflect.DeepEqual(got.Models, provider.Models) {
			t.Fatalf("trial %d: model or harness projection changed", trial)
		}
	}
}

func TestCatalogSnapshotOwnsItsReturnedMetadata(t *testing.T) {
	for _, cfg := range []struct {
		providers, models int
		registered        bool
	}{
		{1, 1, false}, {1, 8, false}, {1, 9, false}, {1, 16, false},
		{1, 128, false}, {8, 128, false}, {1, 1, true}, {1, 128, true},
	} {
		r := snapshotCatalogFixture(cfg.providers, cfg.models, cfg.registered)
		before := r.Snapshot()
		for i, provider := range r.providers {
			if !reflect.DeepEqual(before.Providers[i].Harnesses, referenceHarnessProjection(r, provider)) {
				t.Fatalf("%+v: unexpected harness metadata before mutation", cfg)
			}
		}
		detached := r.Snapshot()
		detached.Providers[0].Models[0] = "modified"
		detached.Providers[0].Harnesses[0].Model = "modified"
		if !reflect.DeepEqual(before, r.Snapshot()) {
			t.Fatalf("%+v: changing the returned snapshot altered registry metadata", cfg)
		}
	}
}
