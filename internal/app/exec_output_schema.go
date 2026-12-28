package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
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
				// jsonschema/v5 skips the check when the enum is empty.
				if list, ok := item.([]any); !ok || len(list) == 0 || len(list) > 32 {
					return false
				}
			case "minItems", "maxItems", "minProperties", "maxProperties", "minLength", "maxLength":
				// Accept integer values such as 1.0 and 1e0 without rounding
				// fractions before the compiler converts the bound to int.
				number, ok := item.(json.Number)
				if !ok {
					return false
				}
				n, valid := new(big.Rat).SetString(number.String())
				if !valid || !n.IsInt() || n.Sign() < 0 || n.Num().Cmp(big.NewInt(execSchemaSize)) > 0 {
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
	if err := execTurnOutcome(result, outcome, nil); err != nil {
		return err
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
