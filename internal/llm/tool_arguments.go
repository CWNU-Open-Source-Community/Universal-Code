package llm

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"
)

// Keep the standard syntax and nesting limits for ordinary tool arguments.
func validToolArguments(raw []byte) bool {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return false
	}
	if simpleUniqueKeys(raw) {
		return true
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return uniqueJSONValue(decoder, 0, nil)
}

// After syntax validation, every member name must end in a quote followed
// by optional whitespace and a colon. If all candidates are plain and unique
// across the entire document, avoid decoding large string or array values.
// Escapes, ambiguous boundaries and keys reused across objects need the
// scoped decoder below. Extra colons in string values can only add candidates.
func simpleUniqueKeys(raw []byte) bool {
	keys := map[string]bool{}
	for {
		before, rest, found := bytes.Cut(raw, []byte(":"))
		if !found {
			return true
		}
		raw = rest
		before = bytes.TrimRight(before, " \t\r\n")
		if len(before) == 0 || before[len(before)-1] != '"' {
			continue
		}
		before = before[:len(before)-1]
		i := bytes.LastIndexByte(before, '"')
		if i < 0 || i > 0 && before[i-1] == '\\' {
			return false
		}
		name := before[i+1:]
		if bytes.IndexByte(name, '\\') >= 0 || keys[string(name)] {
			return false
		}
		keys[string(name)] = true
	}
}

// Consume one value, comparing decoded member names within their own object.
// Native replay has a separate depth and node budget from tool arguments.
func uniqueJSONValue(decoder *json.Decoder, depth int, allow func(int) bool) bool {
	if allow != nil && !allow(depth) {
		return false
	}
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	delim, structured := token.(json.Delim)
	if !structured {
		return true
	}
	if delim != '{' && delim != '[' {
		return false
	}
	keys := map[string]bool{}
	for decoder.More() {
		if delim == '{' {
			key, err := decoder.Token()
			name, ok := key.(string)
			if err != nil || !ok || keys[name] {
				return false
			}
			keys[name] = true
		}
		if !uniqueJSONValue(decoder, depth+1, allow) {
			return false
		}
	}
	closing, err := decoder.Token()
	return err == nil && (delim == '{' && closing == json.Delim('}') || delim == '[' && closing == json.Delim(']'))
}
