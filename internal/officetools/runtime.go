// Package officetools runs the optional document engine on one authorized file.
package officetools

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/subprocess"
)

const maxDocumentBytes = 32 << 20

//go:embed runtime/office.mjs
var officeScript string

type Request struct {
	Action, Name, Format string
	Page                 int
	Sheet, Range         string
}

type Output struct {
	Data            []byte
	MIME, Extension string
	PageCount       int
}

type Runtime struct{ directory, node string }

var outputMIME = map[string]string{
	"png": "image/png", "pdf": "application/pdf", "txt": "text/plain", "csv": "text/csv",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"ods":  "application/vnd.oasis.opendocument.spreadsheet", "odt": "application/vnd.oasis.opendocument.text",
	"odp": "application/vnd.oasis.opendocument.presentation",
}

func OpenDefault() (*Runtime, error) {
	dir, err := DefaultDirectory()
	if err != nil {
		return nil, err
	}
	if err := checkRuntimeLayout(dir); err != nil {
		return nil, fmt.Errorf("Office runtime unavailable; install it with universal-code office install: %w", err)
	}
	node, err := officeNode()
	if err != nil {
		return nil, err
	}
	return &Runtime{directory: dir, node: node}, nil
}

func officeNode() (string, error) {
	node, err := exec.LookPath("node")
	if err != nil || !filepath.IsAbs(node) {
		return "", errors.New("Office requires Node.js 22.19 or newer on PATH")
	}
	return node, nil
}

// DefaultDirectory resolves the configured installation against the current application home.
func DefaultDirectory() (string, error) {
	if dir := os.Getenv("UNIVERSAL_CODE_OFFICE_RUNTIME"); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", errors.New("UNIVERSAL_CODE_OFFICE_RUNTIME must be absolute")
		}
		return filepath.Clean(dir), nil
	}
	home := strings.TrimSpace(os.Getenv("UNIVERSAL_CODE_HOME"))
	if home == "" {
		base, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = homepath.Default(base)
	}
	if !filepath.IsAbs(home) {
		return "", errors.New("Office runtime requires an absolute application home")
	}
	return filepath.Join(home, "office", "0.2.4"), nil
}

func (r *Runtime) Execute(ctx context.Context, request Request, data []byte) (Output, error) {
	input := strings.ToLower(strings.TrimPrefix(filepath.Ext(request.Name), "."))
	if !slices.Contains([]string{"doc", "docx", "odt", "xls", "xlsx", "ods", "ppt", "pptx", "odp", "pdf"}, input) {
		return Output{}, errors.New("unsupported Office input format")
	}
	if len(data) == 0 || len(data) > maxDocumentBytes {
		return Output{}, errors.New("Office input must be between 1 byte and 32 MiB")
	}
	format := strings.ToLower(request.Format)
	switch request.Action {
	case "render":
		if (format != "" && format != "png") || request.Page < 0 {
			return Output{}, errors.New("Office rendering produces PNG and takes a positive page number")
		}
		format = "png"
	case "convert":
		if _, ok := outputMIME[format]; !ok || format == "png" {
			return Output{}, errors.New("unsupported Office conversion format")
		}
	case "recalculate":
		if format == "" {
			format = "xlsx"
		}
		if format != "xlsx" && format != "ods" {
			return Output{}, errors.New("recalculation requires XLSX or ODS output")
		}
	default:
		return Output{}, errors.New("unknown Office operation")
	}
	dir, err := os.MkdirTemp("", "universal-code-office-")
	if err != nil {
		return Output{}, err
	}
	defer os.RemoveAll(dir)
	args, err := json.Marshal(map[string]any{"input": input, "format": format, "action": request.Action, "page": request.Page, "sheet": request.Sheet, "range": request.Range})
	if err != nil {
		return Output{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "request.json"), args, 0600); err != nil {
		return Output{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "input."+input), data, 0600); err != nil {
		return Output{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := subprocess.CommandContext(ctx, r.node, "--input-type=module", "-", r.directory)
	cmd.Dir = dir
	cmd.Env = documentEngineEnvironment()
	cmd.Stdin = strings.NewReader(officeScript)
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Output{}, ctx.Err()
		}
		return Output{}, fmt.Errorf("Office %s failed: %w: %.1500s", request.Action, err, strings.TrimSpace(diagnostic.String()))
	}
	meta, err := os.ReadFile(filepath.Join(dir, "result.json"))
	if err != nil {
		return Output{}, err
	}
	var result struct{ PageCount int }
	if err := json.Unmarshal(meta, &result); err != nil {
		return Output{}, err
	}
	f, err := os.Open(filepath.Join(dir, "output."+format))
	if err != nil {
		return Output{}, err
	}
	defer f.Close()
	out, err := io.ReadAll(io.LimitReader(f, maxDocumentBytes+1))
	if err != nil {
		return Output{}, err
	}
	if len(out) == 0 || len(out) > maxDocumentBytes {
		return Output{}, errors.New("Office output is empty or exceeds 32 MiB")
	}
	return Output{Data: out, Extension: format, MIME: outputMIME[format], PageCount: result.PageCount}, nil
}

func cleanNodeEnvironment() []string {
	return slices.DeleteFunc(os.Environ(), func(e string) bool {
		key, _, _ := strings.Cut(e, "=")
		return strings.HasPrefix(strings.ToUpper(key), "NODE_")
	})
}

var credentialEnvironmentName = regexp.MustCompile(
	`(?i)(?:^|_)(?:TOKEN|SECRET|PASSWORD|PASSWD|PASS|PWD|PASSPHRASE|KEYS?|CREDENTIALS?|AUTH|AUTHORIZATION|COOKIE|BEARER|PAT)(?:_|$)`)

// documentEngineEnvironment is what the child that parses an untrusted
// document receives. Next to cleanNodeEnvironment it withholds variables named
// like credentials and any value that redacts. Both are best effort: a secret
// under an unrelated name still passes. npm ci keeps cleanNodeEnvironment
// because it needs the network configuration, proxies included.
func documentEngineEnvironment() []string {
	return slices.DeleteFunc(cleanNodeEnvironment(), func(e string) bool {
		key, _, _ := strings.Cut(e, "=")
		return credentialEnvironmentName.MatchString(key) || redact.String(e) != e
	})
}
