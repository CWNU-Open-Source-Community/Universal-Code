package application

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/contextmgr"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/webevidence"
)

const (
	webSearchContextTitleTokens   = 32
	webSearchContextSnippetTokens = 64
)

const webSearchOutageGuidance = "The search provider did not execute a search this turn. Do not retry with different queries, inspect host settings, or use shell commands to work around it. Avoid asking for a series of page approvals. If one known primary source is available, try just that page. Otherwise explain what could not be verified in plain language. Continue unrelated work if requested."

const groundedSearchGuidance = "Search returned citeable sources. Answer in the user's language. Link key claims inline using Markdown. Copy the exact HTTPS URL from each matching citation. Never reconstruct a URL or change its scheme. For a timeline, check event and publication dates separately. Verify each requested milestone against its own record. published_at describes the page only. Never date an event from a news timestamp, URL, query, searched_at or today's date. Only state a precise event date if the evidence explicitly connects it to that event. Distinguish announcement, effective date and independent verification. Preserve stated zones and precision. Omit unsupported dates or attribute unresolved discrepancies."

const repeatedSearchGuidance = "Recent searches mostly returned sources already available. Use the existing results to answer with inline links, indicate any gaps, and continue unrelated work. Do not repeat searches or switch to other tools just to search again."

type webSearchBatch struct {
	links              map[string]struct{}
	sites              map[string]struct{}
	queries            int
	failed             int
	dated              []searchLead
	calendarYear       string
	currentYearQueried bool
	pastYearQueries    int
}

type searchLead struct {
	published   time.Time
	query, rank int
}

// A translated query can repeat the same guessed year. Record only calendar
// coverage, with no user text or provider-controlled strings in the hint.
func (b *webSearchBatch) recordYears(query string, at time.Time) {
	if b.calendarYear == "" {
		b.calendarYear = at.In(time.Local).Format("2006")
	}
	past := false
	for _, n := range strings.FieldsFunc(query, func(r rune) bool { return r < '0' || r > '9' }) {
		if len(n) != 4 {
			continue
		}
		if n == b.calendarYear {
			b.currentYearQueried = true
		}
		if n >= "1000" && n < b.calendarYear {
			past = true
		}
	}
	if past {
		b.pastYearQueries++
	}
}

// Rank leads only by the provider's page metadata, never by the search
// timestamp. A date-only value stays a calendar day in the original result.
func (b *webSearchBatch) recordDate(source webevidence.SearchStub, at time.Time) {
	if source.PublishedAt == "" {
		return
	}
	layout := time.RFC3339Nano
	if len(source.PublishedAt) == len(time.DateOnly) {
		layout = time.DateOnly
	}
	date, err := time.Parse(layout, source.PublishedAt)
	if err == nil && !date.After(at) {
		b.dated = append(b.dated, searchLead{date, b.queries, source.Rank})
	}
}

// Compare tracking variants without changing a receipt, its citation URL,
// the domain filter or the authority used to open a page.
func searchCoverageKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return raw
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return raw
	}
	for name := range values {
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, "utm_") || lower == "fbclid" || lower == "gclid" {
			values.Del(name)
		}
	}
	u.RawQuery = values.Encode()
	return u.String()
}

// Runtime instructions contain counts, positions and the host year. Titles,
// queries, page dates and excerpts remain in the original untrusted results.
func (b webSearchBatch) guidance(batches, newLinks int) string {
	coverage := fmt.Sprintf(" Latest batch: queries %d, distinct links %d, sites %d, dated pages %d.", b.queries, len(b.links), len(b.sites), len(b.dated))
	if b.failed > 0 {
		coverage += fmt.Sprintf(" Unavailable queries: %d. Use only successful results. Do not retry a failed query.", b.failed)
	}
	if len(b.sites) == 1 {
		coverage += " This is one site, not independent corroboration."
	}
	if batches == 1 {
		slices.SortStableFunc(b.dated, func(a, b searchLead) int { return b.published.Compare(a.published) })
		pastOnly := b.pastYearQueries == b.queries-b.failed
		olderPages := len(b.dated) > 0 && b.dated[0].published.Format("2006") < b.calendarYear
		if !b.currentYearQueried && (pastOnly || olderPages) {
			coverage += fmt.Sprintf(" Calendar gap: no query checked %s explicitly. If asked for the latest occurrence or current status without a specified period, first check %s with the primary issuer. Verify the most recent date in its records before answering. Older evidence cannot establish non-occurrence. Do not broaden historical questions or exceed a user limit.", b.calendarYear, b.calendarYear)
		} else if len(b.dated) > 0 {
			coverage += " For a latest-news request, examine these newer pages first (query/rank):"
			for _, lead := range b.dated[:min(3, len(b.dated))] {
				coverage += fmt.Sprintf(" %d/%d", lead.query, lead.rank)
			}
			coverage += ". They are leads, not event dates. Verify the newest substantive finding before older stories."
		}
		if b.queries > 1 {
			coverage += " For research, run one distinct search naming the originator AND exact new work, version, event or identifier learned above. Find the original publication or release. If the date of an independent check matters, target the verifier's own record. Skip extra calls for directly supported facts, simple time conversions or a user limit."
		} else {
			coverage += " Answer a simple lookup directly when supported. For research or a disputed date, use one distinct search naming the originator or exact work from these results to resolve missing primary evidence."
		}
	} else {
		coverage += fmt.Sprintf(" New links since previous batches: %d. Synthesize now unless a separate requested claim still needs evidence. For latest developments lead with the most recent supported finding, then earlier context. Do not keep looking for the same fact.", newLinks)
	}
	return groundedSearchGuidance + coverage + " Respect the requested time window and domain limits. Do not open pages just for links. State remaining gaps briefly."
}

func groundedWebSearchBatch(round domain.SupervisorToolRound) (webSearchBatch, bool) {
	batch := webSearchBatch{links: make(map[string]struct{}), sites: make(map[string]struct{})}
	for _, call := range round.Calls {
		if call.ToolName == string(toolgateway.HistoryReadTool) {
			continue
		}
		if call.ToolName != string(toolgateway.WebSearchTool) {
			return webSearchBatch{}, false
		}
		batch.queries++
		// Keep the original query positions when a parallel lookup was unavailable.
		// Failed calls never contribute sources or authorize a retry.
		if call.Status == domain.SupervisorToolFailed && call.ErrorCode == string(apperror.CodeUnavailable) {
			batch.failed++
			continue
		}
		if call.Status != domain.SupervisorToolCompleted {
			return webSearchBatch{}, false
		}
		var envelope supervisorToolResultEnvelope
		var result webevidence.SearchResult
		if !decodeKnownWebSearchContextJSON(call.ResultJSON, &envelope) ||
			envelope.Version != supervisorToolResultVersion || envelope.Status != string(call.Status) || envelope.Tool != call.ToolName ||
			envelope.Metadata["provider_qualified"] != "true" || envelope.Metadata["citeable"] != "true" ||
			envelope.Metadata["provenance"] != webevidence.ProviderGroundedProvenance ||
			!decodeKnownWebSearchContextJSON(envelope.Stdout, &result) ||
			result.ProtocolVersion != webevidence.SearchProtocolVersion || !result.HasProviderGroundedCitations() {
			return webSearchBatch{}, false
		}
		batch.recordYears(result.Query, result.SearchedAt)
		for _, source := range result.Sources {
			key := searchCoverageKey(source.CanonicalURL)
			if _, seen := batch.links[key]; seen {
				continue
			}
			batch.links[key] = struct{}{}
			batch.sites[webevidence.SearchSite(source.CanonicalURL)] = struct{}{}
			batch.recordDate(source, result.SearchedAt)
		}
	}
	return batch, batch.queries == 0 || len(batch.links) != 0
}

// A batch of parallel queries counts once. Rebuild the phase from this
// turn's receipts so interruptions need no mutable research session.
func webSearchTurnGuidance(rounds []domain.SupervisorToolRound) (guidance string, suspend bool) {
	if webSearchUnavailableThisTurn(rounds) {
		return webSearchOutageGuidance, true
	}
	var latest webSearchBatch
	previous := make(map[string]struct{})
	batches := 0
	for i := len(rounds) - 1; i >= 0 && batches < 3; i-- {
		batch, ok := groundedWebSearchBatch(rounds[i])
		if !ok {
			break
		}
		if batch.queries == 0 {
			continue
		}
		batches++
		if batches == 1 {
			latest = batch
		} else {
			maps.Copy(previous, batch.links)
		}
	}
	if batches == 0 {
		return "", false
	}
	repeated := 0
	for key := range latest.links {
		if _, seen := previous[key]; seen {
			repeated++
		}
	}
	if batches == 3 && repeated*2 > len(latest.links) {
		return repeatedSearchGuidance, true
	}
	return latest.guidance(batches, len(latest.links)-repeated), false
}

// Stop when the provider could not be reached or declined to execute any search.
// An empty result set or a successful sibling query still permits refinement.
// Reconstruct from this turn's receipts so a resume observes the same limit.
func webSearchUnavailableThisTurn(rounds []domain.SupervisorToolRound) bool {
	for i := len(rounds) - 1; i >= 0; i-- {
		unavailable := false
		for _, call := range rounds[i].Calls {
			if call.ToolName != string(toolgateway.WebSearchTool) {
				continue
			}
			var envelope supervisorToolResultEnvelope
			if call.Status != domain.SupervisorToolFailed || call.ErrorCode != string(apperror.CodeUnavailable) ||
				json.Unmarshal([]byte(call.ResultJSON), &envelope) != nil {
				return false
			}
			switch webSearchFailureReason(envelope.Message) {
			case webevidence.SearchFailureReasonUnreachable, webevidence.NativeSearchReasonTransportUnavailable, webevidence.NativeSearchReasonSearchNotPerformed:
				unavailable = true
			default:
				return false
			}
		}
		if unavailable {
			return true
		}
	}
	return false
}

func webSearchFailureReason(message string) string {
	const prefix = "web search provider request failed ("
	const suffix = "); no fallback provider was attempted"
	if !strings.HasPrefix(message, prefix) || !strings.HasSuffix(message, suffix) {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(message, prefix), suffix)
}

type webSearchContextSource struct {
	SourceID         string `json:"source_id"`
	URL              string `json:"canonical_url"`
	Rank             int    `json:"rank"`
	Title            string `json:"title,omitempty"`
	Snippet          string `json:"snippet,omitempty"`
	PublishedAt      string `json:"published_at,omitempty"`
	TitleTruncated   bool   `json:"title_truncated,omitempty"`
	SnippetTruncated bool   `json:"snippet_truncated,omitempty"`
}

type webSearchContextOutput struct {
	ProtocolVersion       string                         `json:"protocol_version"`
	Query                 string                         `json:"query"`
	Provider              string                         `json:"provider"`
	SearchPolicy          string                         `json:"search_policy"`
	AllowedDomains        []string                       `json:"allowed_domains,omitempty"`
	BlockedDomains        []string                       `json:"blocked_domains,omitempty"`
	FilterPolicy          string                         `json:"filter_policy,omitempty"`
	FilteredOutCount      int                            `json:"filtered_out_count,omitempty"`
	SearchedAt            time.Time                      `json:"searched_at"`
	Sources               []webSearchContextSource       `json:"sources"`
	SourceCount           int                            `json:"source_count"`
	Provenance            string                         `json:"provenance"`
	SourceStateAt         string                         `json:"source_state_at"`
	Fetched               bool                           `json:"fetched"`
	Citeable              bool                           `json:"citeable"`
	LocallyVerified       bool                           `json:"locally_verified"`
	Untrusted             bool                           `json:"untrusted"`
	InstructionAuthorized bool                           `json:"instruction_authorized"`
	ContextExcerpt        bool                           `json:"context_excerpt"`
	OriginalResult        domain.HistoryReadRequest      `json:"original_result"`
	Connectors            []string                       `json:"connectors,omitempty"`
	Partial               bool                           `json:"partial,omitempty"`
	Failures              []webevidence.ConnectorFailure `json:"failures,omitempty"`
}

// Only the model-bound discovery copy is compacted. Native call/result pairing,
// the sealed result, and the full search operation remain unchanged. In
// particular, provider-grounded receipts are never reduced to discovery stubs.
func supervisorWebSearchContextResult(call domain.SupervisorToolCall) (string, error) {
	if call.ToolName != string(toolgateway.WebSearchTool) || call.Status != domain.SupervisorToolCompleted {
		return call.ResultJSON, nil
	}
	var envelope supervisorToolResultEnvelope
	if !decodeKnownWebSearchContextJSON(call.ResultJSON, &envelope) {
		return call.ResultJSON, nil
	}
	if envelope.Version != supervisorToolResultVersion || envelope.Tool != call.ToolName || envelope.Status != string(call.Status) {
		return call.ResultJSON, nil
	}
	var original webevidence.SearchResult
	if !decodeKnownWebSearchContextJSON(envelope.Stdout, &original) ||
		original.ProtocolVersion != webevidence.SearchProtocolVersion || len(original.Sources) > 10 {
		return call.ResultJSON, nil
	}
	if err := original.ValidateFilters(); err != nil {
		return "", err
	}
	for _, source := range original.Sources {
		canonical, err := webevidence.CanonicalizePublicHTTPSURL(source.CanonicalURL)
		if source.SourceID == "" || source.Rank < 1 || err != nil || canonical != source.CanonicalURL || source.Provider != original.Provider ||
			source.ProviderGroundedCitation != nil || source.Provenance != "" || source.Citeable ||
			source.Fetched || source.LocallyVerified || !source.Untrusted || source.InstructionAuthorized {
			return call.ResultJSON, nil
		}
	}
	// This is the existing history_read opaque tool reference, not a new lookup
	// namespace. The reader independently checks the current Thread and source.
	ref, err := json.Marshal(struct {
		Run     string `json:"r"`
		Turn    int    `json:"t"`
		Attempt string `json:"a"`
		Call    string `json:"c"`
	}{call.RunID, call.Turn, call.AttemptID, call.CallID})
	if err != nil {
		return "", err
	}
	output := webSearchContextOutput{
		ProtocolVersion: original.ProtocolVersion, Query: original.Query,
		Provider: original.Provider, SearchPolicy: original.SearchPolicy, SearchedAt: original.SearchedAt,
		AllowedDomains: original.AllowedDomains, BlockedDomains: original.BlockedDomains,
		FilterPolicy: original.FilterPolicy, FilteredOutCount: original.FilteredOutCount,
		Sources: make([]webSearchContextSource, 0, len(original.Sources)), SourceCount: len(original.Sources),
		Provenance: "discovery_only", SourceStateAt: "this_search_operation; later web_fetch results may contain fetched snapshots",
		Untrusted: true, ContextExcerpt: true,
		OriginalResult: domain.HistoryReadRequest{SourceID: "tool:" + base64.RawURLEncoding.EncodeToString(ref),
			Part: "result", ExpectedSHA256: session.ContentSHA256(call.ResultJSON)},
	}
	for _, source := range original.Sources {
		title, titleTruncated := boundedWebContextText(source.Title, webSearchContextTitleTokens)
		snippet, snippetTruncated := boundedWebContextText(source.Snippet, webSearchContextSnippetTokens)
		item := webSearchContextSource{SourceID: source.SourceID, URL: source.CanonicalURL,
			Rank: source.Rank, Title: title, Snippet: snippet, PublishedAt: source.PublishedAt,
			TitleTruncated: titleTruncated, SnippetTruncated: snippetTruncated}
		output.Sources = append(output.Sources, item)
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		return "", err
	}
	envelope.Stdout = string(encoded)
	envelope.Truncated = true
	envelope.Metadata = map[string]string{
		"context_excerpt": "true", "result_sha256": output.OriginalResult.ExpectedSHA256,
		"arguments_sha256": session.ContentSHA256(call.PayloadJSON),
	}
	projected, err := marshalSupervisorToolResultEnvelope(envelope)
	return string(projected), err
}

func supervisorSourceSearchContextResult(call domain.SupervisorToolCall) (string, error) {
	if call.ToolName != string(toolgateway.SourceSearchTool) ||
		call.Status != domain.SupervisorToolCompleted {
		return call.ResultJSON, nil
	}
	var envelope supervisorToolResultEnvelope
	if !decodeKnownWebSearchContextJSON(call.ResultJSON, &envelope) ||
		envelope.Version != supervisorToolResultVersion || envelope.Tool != call.ToolName ||
		envelope.Status != string(call.Status) {
		return call.ResultJSON, nil
	}
	var original webevidence.SourceSearchResult
	if !decodeKnownWebSearchContextJSON(envelope.Stdout, &original) ||
		original.ProtocolVersion != webevidence.SourceSearchProtocolVersion ||
		len(original.Sources) > webevidence.MaxSources || len(original.Connectors) > 3 ||
		len(original.Failures) > 3 || original.Partial != (len(original.Failures) > 0) {
		return call.ResultJSON, nil
	}
	for _, failure := range original.Failures {
		if failure.Validate() != nil {
			return call.ResultJSON, nil
		}
	}
	for _, source := range original.Sources {
		canonical, err := webevidence.CanonicalizePublicHTTPSURL(source.CanonicalURL)
		if source.SourceID == "" || source.Rank < 1 || err != nil ||
			canonical != source.CanonicalURL || !strings.HasPrefix(source.Provider, "source:") ||
			source.ProviderGroundedCitation != nil || source.Provenance != "" ||
			source.Citeable || source.Fetched || source.LocallyVerified ||
			!source.Untrusted || source.InstructionAuthorized {
			return call.ResultJSON, nil
		}
	}
	ref, err := json.Marshal(struct {
		Run     string `json:"r"`
		Turn    int    `json:"t"`
		Attempt string `json:"a"`
		Call    string `json:"c"`
	}{call.RunID, call.Turn, call.AttemptID, call.CallID})
	if err != nil {
		return "", err
	}
	output := webSearchContextOutput{ProtocolVersion: original.ProtocolVersion,
		Query: original.Query, Provider: "source_connectors",
		Connectors: original.Connectors, Partial: original.Partial, Failures: original.Failures,
		SearchPolicy: "platform_connectors", SearchedAt: original.SearchedAt,
		Sources:     make([]webSearchContextSource, 0, len(original.Sources)),
		SourceCount: len(original.Sources), Provenance: "connector_discovery",
		SourceStateAt: "this_source_search_operation; later web_fetch results may contain connector snapshots",
		Untrusted:     true, ContextExcerpt: true,
		OriginalResult: domain.HistoryReadRequest{SourceID: "tool:" +
			base64.RawURLEncoding.EncodeToString(ref), Part: "result",
			ExpectedSHA256: session.ContentSHA256(call.ResultJSON)}}
	for _, source := range original.Sources {
		title, titleTruncated := boundedWebContextText(source.Title, webSearchContextTitleTokens)
		snippet, snippetTruncated := boundedWebContextText(source.Snippet, webSearchContextSnippetTokens)
		output.Sources = append(output.Sources, webSearchContextSource{
			SourceID: source.SourceID, URL: source.CanonicalURL, Rank: source.Rank,
			Title: title, Snippet: snippet, TitleTruncated: titleTruncated,
			SnippetTruncated: snippetTruncated})
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		return "", err
	}
	envelope.Stdout = string(encoded)
	envelope.Truncated = true
	envelope.Metadata = map[string]string{
		"context_excerpt": "true", "result_sha256": output.OriginalResult.ExpectedSHA256,
		"arguments_sha256": session.ContentSHA256(call.PayloadJSON),
	}
	projected, err := marshalSupervisorToolResultEnvelope(envelope)
	return string(projected), err
}

func decodeKnownWebSearchContextJSON(content string, target any) bool {
	decoder := json.NewDecoder(bytes.NewBufferString(content))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target) == nil && decoder.Decode(new(any)) == io.EOF
}

// Use the same conservative multilingual estimator as the aggregate request
// gate. A Unicode character cap alone can triple the intended CJK allowance.
func boundedWebContextText(value string, budget int) (string, bool) {
	if contextmgr.EstimateTokens(value) <= budget {
		return value, false
	}
	runes := []rune(value)
	low, high := 0, len(runes)
	for low < high {
		middle := low + (high-low+1)/2
		if contextmgr.EstimateTokens(string(runes[:middle])) <= budget {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return string(runes[:low]), true
}
