package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/contextmgr"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/webevidence"
)

func TestWebSearchUnavailableThisTurn(t *testing.T) {
	search := func(reason string) domain.SupervisorToolCall {
		body, _ := json.Marshal(supervisorToolResultEnvelope{Message: "web search provider request failed (" + reason + "); no fallback provider was attempted"})
		return domain.SupervisorToolCall{ToolName: "web_search", Status: domain.SupervisorToolFailed, ErrorCode: "UNAVAILABLE", ResultJSON: string(body)}
	}
	outage := search(webevidence.SearchFailureReasonUnreachable)
	empty := search(webevidence.SearchFailureReasonNoUsableResults)
	ok := domain.SupervisorToolCall{ToolName: "web_search", Status: domain.SupervisorToolCompleted}
	for _, tc := range []struct {
		calls []domain.SupervisorToolCall
		want  bool
	}{
		{[]domain.SupervisorToolCall{outage, outage}, true},
		{[]domain.SupervisorToolCall{search(webevidence.NativeSearchReasonTransportUnavailable)}, true},
		{[]domain.SupervisorToolCall{search(webevidence.NativeSearchReasonSearchNotPerformed)}, true},
		{[]domain.SupervisorToolCall{search(webevidence.NativeSearchReasonSearchNotPerformed), ok}, false},
		{[]domain.SupervisorToolCall{outage, ok}, false},
		{[]domain.SupervisorToolCall{outage, empty}, false},
		{[]domain.SupervisorToolCall{empty}, false},
		{[]domain.SupervisorToolCall{search("unknown")}, false},
	} {
		rounds := []domain.SupervisorToolRound{{Calls: tc.calls}, {Calls: []domain.SupervisorToolCall{{ToolName: "web_fetch"}}}}
		if webSearchUnavailableThisTurn(rounds) != tc.want {
			t.Errorf("unexpected search availability for %#v", tc.calls)
		}
	}
}

func TestSupervisorSourceSearchContextPreservesFailuresAndOriginalReceipt(t *testing.T) {
	call, _ := searchContextFixture(t)
	call.ToolName = "source_search"
	original := webevidence.SourceSearchResult{ProtocolVersion: webevidence.SourceSearchProtocolVersion,
		Query: "search", Connectors: []string{"github"}, SearchedAt: call.CreatedAt, Partial: true,
		Sources: []webevidence.SearchStub{}, Failures: []webevidence.ConnectorFailure{{Connector: "github", Code: "rate_limited",
			HTTPStatus: 403, Endpoint: "https://api.github.com/search/issues?q=search", RateLimitReset: "1789923975", RemoteRequestID: "request-id"}}}
	encoded, _ := json.Marshal(original)
	envelope, err := marshalSupervisorToolResultEnvelope(supervisorToolResultEnvelope{Version: supervisorToolResultVersion,
		Tool: call.ToolName, Status: "completed", Stdout: string(encoded)})
	if err != nil {
		t.Fatal(err)
	}
	call.ResultJSON = string(envelope)
	projected, err := supervisorSourceSearchContextResult(call)
	if err != nil {
		t.Fatal(err)
	}
	var outer supervisorToolResultEnvelope
	var output webSearchContextOutput
	if json.Unmarshal([]byte(projected), &outer) != nil || json.Unmarshal([]byte(outer.Stdout), &output) != nil {
		t.Fatal("invalid projection")
	}
	if !output.Partial || !reflect.DeepEqual(output.Failures, original.Failures) || !reflect.DeepEqual(output.Connectors, original.Connectors) ||
		output.OriginalResult.ExpectedSHA256 != session.ContentSHA256(call.ResultJSON) || output.SourceCount != 0 || !output.ContextExcerpt {
		t.Fatalf("lost connector failure or receipt identity: %+v", output)
	}
}

func searchContextFixture(t *testing.T) (domain.SupervisorToolCall, webevidence.SearchResult) {
	t.Helper()
	at := time.Date(2026, 9, 13, 15, 0, 0, 0, time.UTC)
	result := webevidence.SearchResult{ProtocolVersion: webevidence.SearchProtocolVersion,
		Query: "精确搜索 query", Provider: "test-search", SearchPolicy: "web", SearchedAt: at,
		Sources: []webevidence.SearchStub{{SourceID: "source-context", CanonicalURL: "https://example.com/paper",
			Provider: "test-search", Rank: 1, Untrusted: true, PublishedAt: "2026-08-01",
			Title: strings.Repeat("论文🙂e\u0301", 30), Snippet: strings.Repeat("原文摘要 保留完整回读。", 100)}}}
	call := domain.SupervisorToolCall{RunID: "run-context", AttemptID: "attempt-context", Turn: 1,
		CallID: "call-context", Round: 1, Position: 1, ModelAttempt: 1, ToolName: "web_search",
		PayloadJSON:   `{"version":"web_search.v1","query":"精确搜索 query","limit":1}`,
		AuthorityJSON: `{}`, Status: domain.SupervisorToolCompleted, CreatedAt: at, CompletedAt: &at}
	call.ResultJSON = searchContextEnvelope(t, result)
	return call, result
}

func searchContextEnvelope(t *testing.T, result webevidence.SearchResult) string {
	t.Helper()
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := marshalSupervisorToolResultEnvelope(supervisorToolResultEnvelope{
		Version: supervisorToolResultVersion, Tool: "web_search", Status: "completed", Stdout: string(encoded),
		Metadata: map[string]string{"provider": result.Provider, "untrusted_output": "true"}})
	if err != nil {
		t.Fatal(err)
	}
	return string(envelope)
}

func TestSupervisorWebSearchContextPreservesIdentitiesAndBoundedUnicode(t *testing.T) {
	call, original := searchContextFixture(t)
	before := call.ResultJSON
	projected, err := supervisorWebSearchContextResult(call)
	if err != nil {
		t.Fatal(err)
	}
	var outer supervisorToolResultEnvelope
	var output webSearchContextOutput
	if json.Unmarshal([]byte(projected), &outer) != nil || json.Unmarshal([]byte(outer.Stdout), &output) != nil {
		t.Fatal("invalid projected JSON")
	}
	if call.ResultJSON != before || outer.Status != string(call.Status) || outer.Tool != call.ToolName ||
		outer.Metadata["result_sha256"] != session.ContentSHA256(before) || outer.Metadata["arguments_sha256"] != session.ContentSHA256(call.PayloadJSON) ||
		output.OriginalResult.ExpectedSHA256 != session.ContentSHA256(before) || output.OriginalResult.Part != "result" ||
		output.Query != original.Query || output.SearchedAt != original.SearchedAt || len(output.Sources) != 1 ||
		!output.Untrusted || output.InstructionAuthorized || output.Citeable || output.Fetched || output.LocallyVerified ||
		!strings.Contains(output.SourceStateAt, "this_search_operation") || !output.ContextExcerpt || !outer.Truncated {
		t.Fatal("projection changed durable evidence, identity, status or discovery qualification")
	}
	source := output.Sources[0]
	if source.PublishedAt != "2026-08-01" || source.SourceID != original.Sources[0].SourceID || source.URL != original.Sources[0].CanonicalURL || source.Rank != 1 ||
		!source.TitleTruncated || !source.SnippetTruncated || !utf8.ValidString(source.Title+source.Snippet) ||
		!strings.HasPrefix(original.Sources[0].Title, source.Title) || !strings.HasPrefix(original.Sources[0].Snippet, source.Snippet) ||
		contextmgr.EstimateTokens(source.Title) > webSearchContextTitleTokens || contextmgr.EstimateTokens(source.Snippet) > webSearchContextSnippetTokens {
		t.Fatal("source identity or explicit Unicode excerpt bounds changed")
	}
	if contextmgr.EstimateTokens(projected) >= contextmgr.EstimateTokens(before) {
		t.Fatal("large discovery result did not become smaller")
	}
}

func TestSupervisorWebSearchContextKeepsQualifiedUnknownAndFailureResults(t *testing.T) {
	call, result := searchContextFixture(t)
	citation, err := webevidence.SealProviderGroundedCitation(webevidence.ProviderGroundedCitation{
		ID: "grounded-context", RunID: call.RunID, SourceID: result.Sources[0].SourceID, URL: result.Sources[0].CanonicalURL,
		Provider: result.Provider, ProviderBinding: strings.Repeat("a", 64), Provenance: webevidence.ProviderGroundedProvenance,
		SearchedAt: result.SearchedAt, ProviderQualified: true, Untrusted: true})
	if err != nil || citation.Validate() != nil {
		t.Fatal("invalid qualified fixture", err)
	}
	for _, kind := range []string{"grounded", "mixed_provider", "citeable", "authorized", "unknown_outer", "unknown_source", "failed"} {
		t.Run(kind, func(t *testing.T) {
			changed := call
			copyResult := result
			copyResult.Sources = append([]webevidence.SearchStub(nil), result.Sources...)
			switch kind {
			case "grounded":
				copyResult.Sources[0].ProviderGroundedCitation = &citation
				copyResult.Sources[0].Citeable = true
				copyResult.Sources[0].Provenance = webevidence.ProviderGroundedProvenance
			case "mixed_provider":
				copyResult.Sources[0].Provider = "old-provider"
			case "citeable":
				copyResult.Sources[0].Citeable = true
			case "authorized":
				copyResult.Sources[0].InstructionAuthorized = true
			case "failed":
				changed.Status = domain.SupervisorToolFailed
			}
			changed.ResultJSON = searchContextEnvelope(t, copyResult)
			if kind == "unknown_outer" {
				changed.ResultJSON = strings.TrimSuffix(changed.ResultJSON, "}") + `,"future_qualification":true}`
			}
			if kind == "unknown_source" {
				var envelope supervisorToolResultEnvelope
				_ = json.Unmarshal([]byte(changed.ResultJSON), &envelope)
				envelope.Stdout = strings.Replace(envelope.Stdout, `"rank":1`, `"rank":1,"future_evidence":"unknown"`, 1)
				encoded, _ := marshalSupervisorToolResultEnvelope(envelope)
				changed.ResultJSON = string(encoded)
			}
			got, err := supervisorWebSearchContextResult(changed)
			if err != nil || got != changed.ResultJSON {
				t.Fatal("unsupported/qualified result was rewritten", err)
			}
		})
	}
}

func groundedSearchContextCall(t *testing.T, link, published string) domain.SupervisorToolCall {
	t.Helper()
	call, result := searchContextFixture(t)
	result.SearchPolicy = "provider_native"
	source := &result.Sources[0]
	source.CanonicalURL, source.PublishedAt = link, published
	source.SourceID = webevidence.StableSourceID(call.RunID, link)
	source.Title = "untrusted story title"
	source.Citeable, source.Provenance = true, webevidence.ProviderGroundedProvenance
	citation, err := webevidence.SealProviderGroundedCitation(webevidence.ProviderGroundedCitation{
		ID: "grounded-context", RunID: call.RunID, SourceID: source.SourceID, URL: link,
		Title: source.Title, Provider: result.Provider, ProviderBinding: strings.Repeat("a", 64),
		Provenance: source.Provenance, SearchedAt: result.SearchedAt, ProviderQualified: true, Untrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	source.ProviderGroundedCitation = &citation
	var env supervisorToolResultEnvelope
	if err := json.Unmarshal([]byte(searchContextEnvelope(t, result)), &env); err != nil {
		t.Fatal(err)
	}
	env.Metadata["provider_qualified"], env.Metadata["citeable"], env.Metadata["provenance"] = "true", "true", source.Provenance
	raw, err := marshalSupervisorToolResultEnvelope(env)
	if err != nil {
		t.Fatal(err)
	}
	call.ResultJSON = string(raw)
	return call
}

func TestWebSearchTurnGuidanceUsesGroundedLeadsThenStopsRepeats(t *testing.T) {
	first := groundedSearchContextCall(t, "https://news.example.com/post", "2026-09-11")
	second := groundedSearchContextCall(t, "https://institute.example.edu/item?id=1", "2026-09-13T21:30:00+08:00")
	round := func(calls ...domain.SupervisorToolCall) domain.SupervisorToolRound {
		return domain.SupervisorToolRound{Calls: calls}
	}
	if hint, stop := webSearchTurnGuidance([]domain.SupervisorToolRound{round(first)}); stop || !strings.Contains(hint, "simple lookup") {
		t.Fatalf("simple search: %q, suspend=%t", hint, stop)
	}
	rounds := []domain.SupervisorToolRound{round(first, second)}
	hint, stop := webSearchTurnGuidance(rounds)
	if stop || !strings.Contains(hint, "queries 2, distinct links 2, sites 2") ||
		!strings.Contains(hint, "2/1 1/1") || !strings.Contains(hint, "original publication") ||
		!strings.Contains(hint, "exact HTTPS URL") {
		t.Fatalf("discovery: %q, suspend=%t", hint, stop)
	}
	for _, untrusted := range []string{"untrusted story", "example.edu", "2026-09-13", "精确搜索", "原文摘要"} {
		if strings.Contains(hint, untrusted) {
			t.Errorf("tool content %q leaked into instructions", untrusted)
		}
	}
	original := groundedSearchContextCall(t, "https://institute.example.edu/item?id=2", "")
	rounds = append(rounds, round(domain.SupervisorToolCall{ToolName: "history_read"}), round(original))
	if hint, stop = webSearchTurnGuidance(rounds); stop || !strings.Contains(hint, "New links since previous batches: 1") || strings.Contains(hint, "one distinct search") {
		t.Fatalf("original record: %q, suspend=%t", hint, stop)
	}
	tracked := groundedSearchContextCall(t, "https://institute.example.edu/item?id=1&utm_source=news", "")
	if hint, stop = webSearchTurnGuidance(append(rounds, round(tracked))); !stop || hint != repeatedSearchGuidance {
		t.Fatalf("tracking-only change counted as a new result: %q, suspend=%t", hint, stop)
	}
	discovery, _ := searchContextFixture(t)
	if hint, stop = webSearchTurnGuidance(append(rounds, round(discovery))); stop || hint != "" {
		t.Fatalf("unqualified discovery treated as a citation: %q, suspend=%t", hint, stop)
	}
}

func TestWebSearchTurnGuidanceIgnoresFutureOrMissingPageDates(t *testing.T) {
	round := domain.SupervisorToolRound{Calls: []domain.SupervisorToolCall{
		groundedSearchContextCall(t, "https://docs.example.com/new", "2026-09-13T15:00:01Z"),
		groundedSearchContextCall(t, "https://www.example.com/old", ""),
	}}
	hint, stop := webSearchTurnGuidance([]domain.SupervisorToolRound{round})
	if stop || !strings.Contains(hint, "distinct links 2, sites 1, dated pages 0") ||
		strings.Contains(hint, "query/rank") || !strings.Contains(hint, "not independent corroboration") {
		t.Fatalf("unexpected coverage: %q, suspend=%t", hint, stop)
	}
}

func TestWebSearchCalendarCrossesLocalYear(t *testing.T) {
	now := time.Date(2027, 1, 1, 1, 30, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	guidance := supervisorWebSearchGuidance(now)
	for _, text := range []string{"2027-01-01 (UTC+08:00)", "2026-12-31 UTC",
		"December 30 2026, December 31 2026, January 1 2027", "January 2027", "explicit dates", "check 2027 first", "year-free search"} {
		if !strings.Contains(guidance, text) {
			t.Errorf("missing %q from calendar: %s", text, guidance)
		}
	}
}

func TestWebSearchTurnGuidanceKeepsSuccessfulSiblingAndOriginalNumber(t *testing.T) {
	temp := domain.SupervisorToolCall{ToolName: "web_search", Status: domain.SupervisorToolFailed, ErrorCode: "UNAVAILABLE"}
	good := groundedSearchContextCall(t, "https://example.org/release", "2026-09-12")
	rounds := []domain.SupervisorToolRound{{Calls: []domain.SupervisorToolCall{temp, good}}}
	hint, stop := webSearchTurnGuidance(rounds)
	if stop || !strings.Contains(hint, "Unavailable queries: 1") || !strings.Contains(hint, "query/rank): 2/1") {
		t.Fatalf("unavailable sibling lost evidence or changed source position: %q, suspend=%t", hint, stop)
	}
	rounds[0].Calls = []domain.SupervisorToolCall{temp}
	if hint, _ := webSearchTurnGuidance(rounds); hint != "" {
		t.Fatalf("no grounded results: %q", hint)
	}
}

func TestWebSearchCalendarNoticesWhenAllAnglesAssumeAnEarlierYear(t *testing.T) {
	at := time.Date(2032, 3, 14, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		queries  []string
		pageDate string
		gap      bool
	}{
		{"translations of same assumption", []string{"2031 release", "2031年 公告"}, "", true},
		{"later report on earlier edition", []string{"2031 archive"}, "2032-03-01", true},
		{"only older pages", []string{"release", "公告"}, "2031-10-01", true},
		{"current year checked", []string{"2031 release", "2032年 公告"}, "2031-10-01", false},
		{"current and previous years", []string{"2031 2032 comparison"}, "", false},
		{"unrestricted and recent", []string{"2031 record", "latest release"}, "2032-02-01", false},
		{"identifier", []string{"report 20311203"}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b webSearchBatch
			for _, query := range tc.queries {
				b.queries++
				b.recordYears(query, at)
				b.recordDate(webevidence.SearchStub{PublishedAt: tc.pageDate, Rank: 1}, at)
			}
			hint := b.guidance(1, 0)
			if strings.Contains(hint, "Calendar gap") != tc.gap {
				t.Fatalf("wrong calendar check: %q", hint)
			}
			if tc.gap && (!strings.Contains(hint, "first check 2032") || !strings.Contains(hint, "historical questions") || strings.Contains(hint, "newer pages first")) {
				t.Fatalf("wrong scope for calendar check: %q", hint)
			}
			if strings.Contains(b.guidance(2, 1), "Calendar gap") {
				t.Fatal("follow-up should not restart the same search")
			}
		})
	}
}
