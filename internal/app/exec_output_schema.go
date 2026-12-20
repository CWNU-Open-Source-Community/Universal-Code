package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/santhosh-tekuri/jsonschema/v5"
)

const (
	execSchemaSize        = 64 * 1024
	execSchemaDialect     = "https://json-schema.org/draft/2020-12/schema"
	execSchemaMaxDepth    = 48
	execSchemaMaxNodes    = 16384
	execSchemaMaxExponent = 1024
)

func loadExecOutputSchema(path string, stream bool) (*jsonschema.Schema, error) {
	if path == "" {
		return nil, nil
	}
	invalid := func(message string) (*jsonschema.Schema, error) {
		return nil, apperror.New(apperror.CodeInvalidArgument, "--output-schema: "+message)
	}
	if stream {
		return invalid("cannot be combined with --stream; streamed events can precede validation")
	}
	raw, err := readExecInputFile(path, execSchemaSize)
	if err != nil {
		return invalid("use a readable regular file up to 64 KiB with no surrounding whitespace in its path")
	}
	value, err := decodeExecSchemaJSON(raw)
	if err != nil {
		return invalid("schema is not a single bounded, unambiguous UTF-8 JSON value")
	}
	root, ok := value.(map[string]any)
	if !ok {
		return invalid("schema must be an object")
	}
	if !supportedExecSchemaNode(root, true) {
		return invalid("schema uses a keyword, dialect, or structure outside the supported inline Draft 2020-12 subset; see docs/usage.md")
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	compiler.LoadURL = func(string) (io.ReadCloser, error) {
		return nil, errors.New("external schema resources are forbidden")
	}
	const resource = "exec-output-schema.json"
	if err := compiler.AddResource(resource, bytes.NewReader(raw)); err != nil {
		return invalid("could not load schema")
	}
	schema, err := compiler.Compile(resource)
	if err != nil {
		return invalid("schema has invalid Draft 2020-12 keyword values")
	}
	return schema, nil
}

// Walk schema positions only: arbitrary JSON values in enum/const and
// property names are not keywords. No references, combinators, regular
// expressions or alternate dialects can reach the compiler.
func supportedExecSchemaNode(value any, root bool) bool {
	switch node := value.(type) {
	case bool:
		return !root
	case map[string]any:
		for key, item := range node {
			switch key {
			case "$schema":
				if !root || item != execSchemaDialect {
					return false
				}
			case "properties":
				children, ok := item.(map[string]any)
				if !ok {
					return false
				}
				for _, child := range children {
					if !supportedExecSchemaNode(child, false) {
						return false
					}
				}
			case "additionalProperties", "items":
				if !supportedExecSchemaNode(item, false) {
					return false
				}
			case "enum":
				if list, ok := item.([]any); !ok || len(list) > 32 {
					return false
				}
			case "minItems", "maxItems", "minProperties", "maxProperties", "minLength", "maxLength":
				// The compiler stores these as machine ints. Keep the
				// supported sizes exact on every architecture.
				number, ok := item.(json.Number)
				n, err := number.Int64()
				if !ok || err != nil || n < 0 || n > execSchemaSize {
					return false
				}
			case "type", "required", "const", "minimum", "maximum", "title", "description":
				// The compiler checks the keyword's type and value.
			default:
				return false
			}
		}
		return true
	}
	return false
}

// A validation failure is a CLI delivery failure, not a rollback. The
// completed turn and original model reply remain in the Thread.
func checkExecOutputSchema(schema *jsonschema.Schema, result application.OneShotResult, outcome error) error {
	if outcome != nil {
		return outcome
	}
	if result.StopReason != "turn_finish" {
		return fmt.Errorf("exec turn did not finish: stop_reason=%s turn_status=%s run_status=%s",
			result.StopReason, result.TurnStatus, result.RunStatus)
	}
	data, err := decodeExecSchemaJSON([]byte(result.Reply))
	message := ""
	if err != nil {
		message = "final reply is not a single bounded, unambiguous UTF-8 JSON value"
	} else if schema.Validate(data) != nil {
		message = "final reply does not match the schema"
	}
	if message == "" {
		return nil
	}
	// The validator may include response values/property names in an error.
	// Keep those out of CLI diagnostics while giving a recovery handle.
	return apperror.New(apperror.CodeFailedPrecondition, fmt.Sprintf("--output-schema: %s (thread %s, run %s; reply retained in the thread)", message, result.ThreadID, result.RunID))
}

func decodeExecSchemaJSON(raw []byte) (any, error) {
	invalid := errors.New("invalid or out-of-bounds JSON")
	if len(raw) > execSchemaSize || !utf8.Valid(raw) || !json.Valid(raw) || !execJSONHasPairedSurrogates(raw) {
		return nil, invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	budget := execSchemaMaxNodes
	var take func(int) (any, error)
	take = func(depth int) (any, error) {
		budget--
		if budget < 0 || depth > execSchemaMaxDepth {
			return nil, invalid
		}
		token, err := decoder.Token()
		if err != nil {
			return nil, invalid
		}
		switch token {
		case json.Delim('{'):
			object := map[string]any{}
			for decoder.More() {
				key, err := decoder.Token()
				name, ok := key.(string)
				if _, seen := object[name]; err != nil || !ok || seen {
					return nil, invalid
				}
				child, err := take(depth + 1)
				if err != nil {
					return nil, err
				}
				object[name] = child
			}
			_, err := decoder.Token()
			return object, err
		case json.Delim('['):
			array := []any{}
			for decoder.More() {
				child, err := take(depth + 1)
				if err != nil {
					return nil, err
				}
				array = append(array, child)
			}
			_, err := decoder.Token()
			return array, err
		}
		if number, ok := token.(json.Number); ok {
			// The validator computes exact rational numbers. Bound the
			// literal and exponent before it allocates a power of ten.
			text := string(number)
			if len(text) > 128 {
				return nil, invalid
			}
			if i := strings.IndexAny(text, "eE"); i >= 0 {
				exponent, err := strconv.Atoi(text[i+1:])
				if err != nil || exponent < -execSchemaMaxExponent || exponent > execSchemaMaxExponent {
					return nil, invalid
				}
			}
		}
		return token, nil
	}
	return take(0)
}

// json.Valid has already checked escape syntax and matching delimiters.
// encoding/json otherwise turns unpaired surrogate escapes into U+FFFD,
// which can validate a different string than the one actually delivered.
func execJSONHasPairedSurrogates(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		value, _ := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		i += 4
		if value >= 0xdc00 && value <= 0xdfff {
			return false
		}
		if value < 0xd800 || value > 0xdbff {
			continue
		}
		if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
			return false
		}
		low, _ := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
		if low < 0xdc00 || low > 0xdfff {
			return false
		}
		i += 6
	}
	return true
}
