// A minimal language server for the application-level diagnostic feedback tests.
// It uses the same framed JSON-RPC transport as a real server.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 3 {
		os.Exit(2)
	}
	mode := os.Args[1]
	maxBytes, err := strconv.Atoi(os.Args[2])
	if err != nil || maxBytes <= 0 {
		os.Exit(2)
	}
	reader := bufio.NewReader(os.Stdin)
	document := struct {
		URI     string `json:"uri"`
		Version int    `json:"version"`
		Text    string `json:"text"`
	}{}
	send := func(value any) {
		raw, _ := json.Marshal(value)
		fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(raw), raw)
	}
	items := func() []any {
		if strings.HasPrefix(mode, "delta") {
			messages := []string{"existing type error"}
			if mode == "delta-large" {
				messages[0] = strings.Repeat("existing type error ", 250)
			}
			if document.Text == "before\n" {
				messages = append(messages, "old type error")
			}
			if document.Text == "broken\n" {
				messages = append(messages, "new type error")
			}
			if (mode == "delta-many" && document.Text == "before\n") || (mode == "delta-many-current" && document.Text == "broken\n") {
				messages = append(messages, "error three", "error four", "error five", "error six")
			}
			values := make([]any, 0, len(messages))
			for _, message := range messages {
				values = append(values, map[string]any{"range": map[string]any{"start": map[string]int{"line": 0, "character": 0}, "end": map[string]int{"line": 0, "character": 6}}, "severity": 1, "message": message})
			}
			return values
		}
		if document.Text != "broken\n" {
			return []any{}
		}
		return []any{map[string]any{"range": map[string]any{"start": map[string]int{"line": 0, "character": 0}, "end": map[string]int{"line": 0, "character": 6}}, "severity": 1, "message": "new type error"}}
	}
	publish := func() {
		if strings.HasPrefix(mode, "push-") {
			params := map[string]any{"uri": document.URI, "diagnostics": items()}
			if mode == "push-current" {
				params["version"] = document.Version
			}
			if mode == "push-old" {
				params["version"] = document.Version - 1
			}
			send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": params})
		}
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			os.Exit(0)
		}
		var length int
		if _, err := fmt.Sscanf(line, "Content-Length: %d", &length); err != nil || length < 0 || length > maxBytes {
			os.Exit(2)
		}
		if _, err := reader.ReadString('\n'); err != nil {
			os.Exit(2)
		}
		raw := make([]byte, length)
		if _, err := io.ReadFull(reader, raw); err != nil {
			os.Exit(2)
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(raw, &request) != nil {
			os.Exit(2)
		}
		if request.Method == "exit" {
			os.Exit(0)
		}
		if request.Method == "textDocument/didOpen" {
			var open struct {
				Document json.RawMessage `json:"textDocument"`
			}
			json.Unmarshal(request.Params, &open)
			json.Unmarshal(open.Document, &document)
			publish()
		}
		if request.Method == "textDocument/didChange" {
			var change struct {
				Document struct {
					URI     string `json:"uri"`
					Version int    `json:"version"`
				} `json:"textDocument"`
				Changes []struct {
					Text string `json:"text"`
				} `json:"contentChanges"`
			}
			json.Unmarshal(request.Params, &change)
			if len(change.Changes) > 0 {
				document.URI, document.Version, document.Text = change.Document.URI, change.Document.Version, change.Changes[0].Text
			}
			publish()
		}
		if len(request.ID) == 0 {
			continue
		}
		var result any
		if request.Method == "initialize" {
			version := "1"
			if mode == "delta-capability-change" {
				if current, err := os.ReadFile("target.txt"); err == nil && string(current) == "broken\n" {
					version = "2"
				}
			}
			result = map[string]any{"capabilities": map[string]any{"diagnosticProvider": true, "textDocumentSync": 1}, "serverInfo": map[string]string{"name": "apply-lsp", "version": version}}
		}
		if request.Method == "textDocument/diagnostic" {
			if (mode == "timeout" && document.Text == "broken\n") || (mode == "baseline-timeout" && document.Text == "before\n") {
				time.Sleep(5 * time.Second)
			}
			if (mode == "crash" && document.Text == "broken\n") || (mode == "baseline-crash" && document.Text == "before\n") {
				os.Exit(3)
			}
			if strings.HasPrefix(mode, "push-") || mode == "pending" {
				send(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32601, "message": "push only"}})
				continue
			}
			result = map[string]any{"kind": "full", "items": items()}
			if mode == "empty-response" {
				result = nil
			}
		}
		send(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
	}
}
