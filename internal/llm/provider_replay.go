package llm

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
)

const MaxProviderReplayBytes = 1024 * 1024

var errProviderReplayLimit = errors.New("provider replay exceeds its storage bound")

// Keep native payloads and parser details inside the adapter. A local size
// limit is distinct from both malformed input and a provider max_tokens stop.
func providerReplayError(provider, message string, cause error) *ProviderError {
	if errors.Is(cause, errProviderReplayLimit) {
		err := NewProviderError(OutcomeInvalidResponse, provider, "provider replay exceeds the local byte limit", nil)
		err.Reason = ProviderFailureReplayLimit
		return err
	}
	err := NewProviderError(OutcomeInvalidResponse, provider, message, nil)
	err.Reason = ProviderFailureProtocolIncompatible
	return err
}

// ProviderReplay is adapter-owned protocol state, never public model output or
// tool authority. Ordinary JSON and diagnostic formatting cannot reveal it.
// Persistence explicitly uses EncodeForStore under the successful-model fence
// and, for ordinary history, the accepted session-message binding.
type ProviderReplay struct {
	version                             int
	provider, model, transport, binding string
	parts                               []providerReplayPart
	calls                               []providerReplayCall
	responseID                          string
}

type providerReplayPart struct {
	Kind      string          `json:"kind"`
	ID        string          `json:"id"`
	Phase     string          `json:"phase,omitempty"`
	Text      string          `json:"text,omitempty"`
	Opaque    json.RawMessage `json:"opaque,omitempty"`
	CallIndex int             `json:"call_index,omitempty"`
}

type providerReplayCall struct {
	WireID        string `json:"wire_id"`
	DurableID     string `json:"durable_id"`
	Name          string `json:"name"`
	PayloadSHA256 string `json:"payload_sha256"`
}

type providerReplayStored struct {
	Version    int                  `json:"version"`
	Provider   string               `json:"provider"`
	Model      string               `json:"model"`
	Transport  string               `json:"transport"`
	Binding    string               `json:"binding"`
	Parts      []providerReplayPart `json:"parts"`
	Calls      []providerReplayCall `json:"calls"`
	ResponseID *string              `json:"response_id,omitempty"`
}

func (*ProviderReplay) String() string   { return "<private provider replay>" }
func (*ProviderReplay) GoString() string { return "<private provider replay>" }

func newProviderReplay(provider, model, transport, binding string,
	parts []providerReplayPart, calls []ToolCall,
) (*ProviderReplay, error) {
	r := &ProviderReplay{version: 1, provider: provider, model: model, transport: transport, binding: binding,
		parts: append([]providerReplayPart(nil), parts...), calls: make([]providerReplayCall, len(calls))}
	for i := range r.parts {
		r.parts[i].Opaque = append(json.RawMessage(nil), r.parts[i].Opaque...)
		r.parts[i].Text = redact.String(r.parts[i].Text)
	}
	for i, call := range calls {
		digest, err := replayPayloadDigest(call.Arguments)
		if err != nil {
			return nil, err
		}
		r.calls[i] = providerReplayCall{WireID: call.ID, DurableID: call.ID, Name: call.Name, PayloadSHA256: digest}
	}
	if _, err := r.EncodeForStore(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *ProviderReplay) Clone() *ProviderReplay {
	if r == nil {
		return nil
	}
	out := *r
	out.parts = append([]providerReplayPart(nil), r.parts...)
	out.calls = append([]providerReplayCall(nil), r.calls...)
	for i := range out.parts {
		out.parts[i].Opaque = append(json.RawMessage(nil), out.parts[i].Opaque...)
	}
	return &out
}

// BindToolCalls preserves the wire identities while binding exactly the batch
// accepted by the application. Hashing uses the router's existing JSON
// redactor; native arguments are never retained as a second source of truth.
func (r *ProviderReplay) BindToolCalls(prepared []ToolCall) (*ProviderReplay, error) {
	if r == nil {
		return nil, nil
	}
	if err := r.validate(); err != nil {
		return nil, err
	}
	if len(prepared) != len(r.calls) {
		return nil, errors.New("provider replay call count changed")
	}
	out := r.Clone()
	for i, call := range prepared {
		if call.Name != out.calls[i].Name {
			return nil, errors.New("provider replay call order changed")
		}
		digest, err := replayPayloadDigest(call.Arguments)
		if err != nil {
			return nil, err
		}
		out.calls[i].DurableID = call.ID
		out.calls[i].PayloadSHA256 = digest
	}
	if err := out.ValidateToolCalls(prepared); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *ProviderReplay) ValidateSource(provider, model string) error {
	if r == nil {
		return nil
	}
	if err := r.validate(); err != nil {
		return err
	}
	if r.provider != provider || r.model != model {
		return errors.New("provider replay source changed")
	}
	return nil
}

func (r *ProviderReplay) matchesSource(provider, model, transport, binding string) bool {
	return r != nil && r.provider == provider && r.model == model && r.transport == transport && r.binding == binding
}

func (r *ProviderReplay) ValidateToolCalls(calls []ToolCall) error {
	if r == nil {
		return nil
	}
	if err := r.validate(); err != nil {
		return err
	}
	if len(calls) != len(r.calls) {
		return errors.New("provider replay call count does not match")
	}
	for i, call := range calls {
		digest, err := replayPayloadDigest(call.Arguments)
		if err != nil {
			return err
		}
		bound := r.calls[i]
		if call.ID != bound.DurableID || call.Name != bound.Name || digest != bound.PayloadSHA256 {
			return errors.New("provider replay does not match the accepted tool batch")
		}
	}
	return nil
}

func replayPayloadDigest(arguments json.RawMessage) (string, error) {
	safe, err := redactModelJSON(arguments)
	if err != nil {
		return "", errors.New("provider replay arguments are invalid")
	}
	digest := sha256.Sum256(safe)
	return hex.EncodeToString(digest[:]), nil
}

// AssistantText is the already-redacted public text from the same native
// response. Its pieces remain separately ordered inside adapter replay.
func (r *ProviderReplay) AssistantText() string {
	if r == nil {
		return ""
	}
	var out strings.Builder
	for _, part := range r.parts {
		if part.Kind == "text" {
			out.WriteString(part.Text)
		}
	}
	return out.String()
}

// ContextBytes conservatively accounts for private protocol state, without
// exposing its contents to a prompt, activity log or context summary.
func (r *ProviderReplay) ContextBytes() int {
	if r == nil {
		return 0
	}
	total := 0
	total += len(r.responseID)
	for _, part := range r.parts {
		total += len(part.Opaque) + len(part.ID) + len(part.Phase)
	}
	return total
}

func (r *ProviderReplay) EncodeForStore() ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	if err := r.validate(); err != nil {
		return nil, err
	}
	value := providerReplayStored{Version: r.version, Provider: r.provider, Model: r.model,
		Transport: r.transport, Binding: r.binding, Parts: r.parts, Calls: r.calls}
	if (r.version == 2 || r.version == 4) && value.Calls == nil {
		value.Calls = []providerReplayCall{}
	}
	if r.responseID != "" {
		value.ResponseID = &r.responseID
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, errors.New("provider replay cannot be encoded")
	}
	if len(raw) > MaxProviderReplayBytes {
		return nil, errProviderReplayLimit
	}
	return raw, nil
}

func DecodeProviderReplay(raw []byte) (*ProviderReplay, error) {
	if len(raw) == 0 || len(raw) > MaxProviderReplayBytes || !utf8.Valid(raw) {
		return nil, errors.New("provider replay must be bounded UTF-8 JSON")
	}
	var value providerReplayStored
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&value) != nil || ensureModelJSONEOF(decoder) != nil {
		return nil, errors.New("provider replay encoding is invalid")
	}
	r := &ProviderReplay{version: value.Version, provider: value.Provider, model: value.Model,
		transport: value.Transport, binding: value.Binding, parts: value.Parts, calls: value.Calls}
	if value.Version != 2 && value.Version != 3 && value.Version != 4 {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		for key := range fields {
			if strings.EqualFold(key, "response_id") {
				return nil, errors.New("provider replay response identity is unsupported")
			}
		}
	}
	if value.ResponseID != nil {
		if value.Version != 2 && value.Version != 3 && value.Version != 4 {
			return nil, errors.New("provider replay response identity is unsupported")
		}
		r.responseID = *value.ResponseID
	}
	if value.Version == 2 && decodeAnthropicReplayJSON(raw, &value) != nil {
		return nil, errors.New("provider replay encoding is invalid")
	}
	if value.Version == 3 && decodeGeminiReplayJSON(raw, &value) != nil {
		return nil, errors.New("provider replay encoding is invalid")
	}
	if value.Version == 4 && decodeKimiReplayJSON(raw, &value) != nil {
		return nil, errors.New("provider replay encoding is invalid")
	}
	if err := r.validate(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *ProviderReplay) validate() error {
	if r != nil && r.version == 4 && r.transport == HarnessTransportOpenAIChatCompletions {
		return validateKimiProviderReplay(r)
	}
	if r != nil && r.version == 3 && r.transport == HarnessTransportOpenAIChatCompletions {
		return validateGeminiProviderReplay(r)
	}
	if r != nil && r.version == 2 && r.transport == HarnessTransportAnthropicMessages {
		return validateAnthropicProviderReplay(r)
	}
	if r == nil || r.version != 1 || r.transport != HarnessTransportOpenAIResponses ||
		r.responseID != "" ||
		!replayIdentity(r.provider) || !replayIdentity(r.model) || !replayDigest(r.binding) ||
		len(r.parts) == 0 || len(r.parts) > MaxProviderOutputItems || len(r.calls) > MaxProviderToolCalls {
		return errors.New("provider replay envelope is invalid")
	}
	wireIDs, durableIDs := map[string]bool{}, map[string]bool{}
	for _, call := range r.calls {
		if !replayIdentity(call.WireID) || !replayIdentity(call.DurableID) || validateToolName(call.Name) != nil ||
			!replayDigest(call.PayloadSHA256) || wireIDs[call.WireID] || durableIDs[call.DurableID] {
			return errors.New("provider replay call bindings are invalid")
		}
		wireIDs[call.WireID], durableIDs[call.DurableID] = true, true
	}
	ids, positions := map[string]bool{}, map[int]bool{}
	size, textBytes := 0, 0
	for _, part := range r.parts {
		if !replayIdentity(part.ID) || ids[part.ID] {
			return errors.New("provider replay item identity is invalid")
		}
		ids[part.ID] = true
		size += len(part.Opaque) + len(part.Text) + len(part.ID) + len(part.Phase)
		if size > MaxProviderReplayBytes {
			return errProviderReplayLimit
		}
		switch part.Kind {
		case "reasoning", "compaction":
			if part.Text != "" || part.Phase != "" || part.CallIndex != 0 || validateReplayOpaque(part) != nil {
				return errors.New("provider replay opaque item is invalid")
			}
		case "text":
			textBytes += len(part.Text)
			if len(part.Opaque) != 0 || part.CallIndex != 0 || !utf8.ValidString(part.Text) || textBytes > MaxModelOutputBytes ||
				redact.String(part.Text) != part.Text || (part.Phase != "" && part.Phase != "commentary" && part.Phase != "final_answer") {
				return errors.New("provider replay public message is invalid")
			}
		case "tool":
			if len(part.Opaque) != 0 || part.Text != "" || part.Phase != "" || part.CallIndex < 0 || part.CallIndex >= len(r.calls) || positions[part.CallIndex] {
				return errors.New("provider replay tool position is invalid")
			}
			positions[part.CallIndex] = true
		default:
			return errors.New("provider replay item kind is unsupported")
		}
	}
	if len(positions) != len(r.calls) {
		return errors.New("provider replay is missing a tool position")
	}
	return nil
}

func validateReplayOpaque(part providerReplayPart) error {
	if len(part.Opaque) == 0 || !utf8.Valid(part.Opaque) {
		return errors.New("invalid opaque JSON")
	}
	var value map[string]json.RawMessage
	if json.Unmarshal(part.Opaque, &value) != nil || value == nil {
		return errors.New("invalid opaque object")
	}
	for key := range value {
		if key != "id" && key != "type" && key != "status" && key != "encrypted_content" &&
			!(part.Kind == "reasoning" && (key == "summary" || key == "content")) {
			return errors.New("unexpected opaque item field")
		}
	}
	var id, kind, status, encrypted string
	if json.Unmarshal(value["id"], &id) != nil || json.Unmarshal(value["type"], &kind) != nil || id != part.ID || kind != part.Kind {
		return errors.New("opaque item identity differs")
	}
	if raw, ok := value["status"]; ok && (json.Unmarshal(raw, &status) != nil || (status != "" && status != "completed")) {
		return errors.New("opaque item is incomplete")
	}
	if raw, ok := value["encrypted_content"]; ok && (json.Unmarshal(raw, &encrypted) != nil || !utf8.ValidString(encrypted)) {
		return errors.New("invalid opaque payload")
	}
	if part.Kind == "compaction" && encrypted == "" {
		return errors.New("missing opaque compaction payload")
	}
	if raw, ok := value["content"]; ok {
		var parts []json.RawMessage
		if _, encryptedPresent := value["encrypted_content"]; encryptedPresent ||
			decodeAnthropicReplayJSON(raw, &parts) != nil ||
			len(parts) == 0 || len(parts) > MaxProviderOutputItems {
			return errors.New("invalid private reasoning content")
		}
		for _, rawPart := range parts {
			var content struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if checkAnthropicReplayFields(rawPart, []string{"type", "text"}, nil) != nil ||
				json.Unmarshal(rawPart, &content) != nil || content.Type != "reasoning_text" ||
				!utf8.ValidString(content.Text) {
				return errors.New("invalid private reasoning content part")
			}
		}
	}
	if raw, ok := value["summary"]; ok {
		if _, err := decodeResponsesSummary(raw); err != nil {
			return err
		}
	}
	return nil
}

func replayIdentity(value string) bool {
	return value != "" && len(value) <= MaxProviderToolIdentity*2 && strings.TrimSpace(value) == value && utf8.ValidString(value) && !strings.ContainsAny(value, "\x00\r\n")
}

func replayDigest(value string) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == sha256.Size && strings.ToLower(value) == value
}
