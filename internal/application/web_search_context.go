package application

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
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

const groundedSearchGuidance = "Search returned citeable sources. Answer the user's question now when supported, in their language, using inline links from the visible results. Do not repeat the same search with different wording or open pages just to cite them. Briefly state any remaining uncertainty."

const repeatedSearchGuidance = "Recent searches mostly returned sources already available. Use the existing results to answer with inline links, indicate any gaps, and continue unrelated work. Do not repeat searches or switch to other tools just to search again."

// A batch of parallel queries counts once. Only stop repeated, grounded
// lookups when a majority of the latest links appeared in the previous two
// batches. Distinct follow-up research, discovery and empty results stay open.
func webSearchTurnGuidance(rounds []domain.SupervisorToolRound) (guidance string, suspend bool) {
	if webSearchUnavailableThisTurn(rounds) {
		return webSearchOutageGuidance, true
	}
	var latest map[string]struct{}
	previous := make(map[string]struct{})
	batches := 0
	for i := len(rounds) - 1; i >= 0 && batches < 3; i-- {
		links := make(map[string]struct{})
		for _, call := range rounds[i].Calls {
			if call.ToolName == string(toolgateway.HistoryReadTool) {
				continue
			}
			if call.ToolName != string(toolgateway.WebSearchTool) || call.Status != domain.SupervisorToolCompleted {
				return guidance, false
			}
			var envelope supervisorToolResultEnvelope
			var result webevidence.SearchResult
			if !decodeKnownWebSearchContextJSON(call.ResultJSON, &envelope) ||
				envelope.Version != supervisorToolResultVersion || envelope.Status != string(call.Status) || envelope.Tool != call.ToolName ||
				envelope.Metadata["provider_qualified"] != "true" || envelope.Metadata["citeable"] != "true" ||
				envelope.Metadata["provenance"] != webevidence.ProviderGroundedProvenance ||
				!decodeKnownWebSearchContextJSON(envelope.Stdout, &result) ||
				result.ProtocolVersion != webevidence.SearchProtocolVersion || !result.HasProviderGroundedCitations() {
				return guidance, false
			}
			for _, source := range result.Sources {
				links[source.CanonicalURL] = struct{}{}
			}
		}
		if len(links) == 0 {
			continue
		}
		batches++
		if latest == nil {
			latest = links
			guidance = groundedSearchGuidance
		} else {
			maps.Copy(previous, links)
		}
	}
	if batches == 3 {
		repeated := 0
		for url := range latest {
			if _, seen := previous[url]; seen {
				repeated++
			}
		}
		if repeated*2 > len(latest) {
			return repeatedSearchGuidance, true
		}
	}
	return guidance, false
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
			Rank: source.Rank, Title: title, Snippet: snippet,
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
