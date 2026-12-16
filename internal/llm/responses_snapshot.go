package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
)

// Compare the decoded, ordered output rather than re-encoding two snapshots.
// An empty content list can become nil when cloned, and a gateway may omit
// the status of a finished reasoning item. Neither changes the logical item.
// Validate the terminal snapshot before selecting it for private replay.
func responsesCompletedOutputEqual(done, terminal []openAIResponsesOutputItem) bool {
	return slices.EqualFunc(done, terminal, func(a, b openAIResponsesOutputItem) bool {
		if a.ID != b.ID || a.Type != b.Type || !a.completedStatus() || !b.completedStatus() ||
			a.Role != b.Role || a.Phase != b.Phase || !slices.Equal(a.Content, b.Content) ||
			a.CallID != b.CallID || a.Name != b.Name || a.Namespace != b.Namespace ||
			a.Arguments != b.Arguments || a.EncryptedContent != b.EncryptedContent {
			return false
		}
		if a.Type != "reasoning" {
			return bytes.Equal(a.Summary, b.Summary)
		}
		left, err := decodeResponsesSummary(a.Summary)
		if err != nil {
			return false
		}
		right, err := decodeResponsesSummary(b.Summary)
		return err == nil && slices.Equal(left, right)
	})
}

type responsesSummaryPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// Share the replay schema. Object key order is immaterial, but section order,
// decoded text and the set of accepted fields must be preserved.
func decodeResponsesSummary(raw json.RawMessage) ([]responsesSummaryPart, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	// Check uniqueness before decoding into a struct or map. Struct matching
	// alone accepts "Text" as an alias and silently overwrites "text".
	var items []json.RawMessage
	if decodeAnthropicReplayJSON(raw, &items) != nil || len(items) > MaxProviderOutputItems {
		return nil, errors.New("invalid reasoning summary")
	}
	if items == nil {
		return nil, nil
	}
	parts := make([]responsesSummaryPart, len(items))
	for i, item := range items {
		if checkAnthropicReplayFields(item, []string{"type", "text"}, nil) != nil ||
			json.Unmarshal(item, &parts[i]) != nil || parts[i].Type != "summary_text" {
			return nil, errors.New("invalid reasoning summary item")
		}
	}
	return parts, nil
}
