package app

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLocalImportsUseLiteralFilenames(t *testing.T) {
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	run := func(wantOK bool, args ...string) string {
		t.Helper()
		out, stderr, code := executeTestCommand(t, args...)
		if (code == 0) != wantOK {
			t.Fatalf("%v: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		}
		return out
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runID := runIDPattern.FindString(run(true, "run", "create", "local imports", "--profile", "code", "--max-tool-calls", "10"))
	write("note", "wrong-neighbor")
	write(" note", "selected-note")
	id := noteIDPattern.FindString(run(true, "note", "create", runID, "source", "--content-file", " note"))
	if !strings.Contains(run(true, "note", "show", id), "selected-note") {
		t.Fatal("read neighboring note content")
	}
	write("tool", `{"title":"neighbor-tool","content":"wrong"}`)
	write(" tool", `{"title":"selected-tool","content":"requested"}`)
	created := run(true, "tool", "invoke", "note_create", "--run", runID, "--operation-key", "file-path-tool", "--payload-file", " tool")
	if !strings.Contains(run(true, "note", "show", noteIDPattern.FindString(created)), "selected-tool") {
		t.Fatal("read neighboring tool payload")
	}
	writePrice := func(path, id string) {
		now := time.Now().UTC()
		write(path, fmt.Sprintf(`{"protocol_version":"price_snapshot.v1","id":%q,"source":"operator_import","currency":"USD","imported_by":"cli","valid_from":%q,"valid_until":%q,"entries":[{"provider":"demo","model":"fixture","input_per_million_micros":2,"output_per_million_micros":3}]}`,
			id, now.Add(-time.Hour).Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339)))
	}
	writePrice("price", "prices-neighbor")
	writePrice(" price", "prices-selected")
	if !strings.Contains(run(true, "provider", "price-import", "--file", " price"), "id: prices-selected") {
		t.Fatal("imported neighboring price table")
	}
	// Each trimmed neighbor still exists; a missing exact name must not open it.
	for _, missing := range []string{"", "  note"} {
		run(false, "note", "update", id, "--content-file", missing)
	}
	for _, missing := range []string{"", "  tool"} {
		run(false, "tool", "invoke", "note_create", "--run", runID, "--operation-key", "file-path-missing", "--payload-file", missing)
	}
	for _, missing := range []string{"", "  price"} {
		run(false, "provider", "price-import", "--file", missing)
	}
	if runtime.GOOS != "windows" {
		for _, name := range []string{"note ", " "} {
			write(name, "literal-only")
			run(true, "note", "update", id, "--content-file", name)
			if !strings.Contains(run(true, "note", "show", id), "literal-only") {
				t.Fatalf("lost exact name %q", name)
			}
		}
	}
}
