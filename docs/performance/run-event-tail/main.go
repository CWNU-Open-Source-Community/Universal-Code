//go:build ignore

// Run explicitly from the repository root. Only a disposable database is used.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// Read the SQL literal from the real method to avoid benchmarking a stale copy.
func currentTailQuery() string {
	f, err := parser.ParseFile(token.NewFileSet(), "internal/store/read_pages.go", nil, 0)
	must(err)
	var queries []string
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "LatestRunEventSequence" {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "QueryRowContext" {
				return true
			}
			lit, ok := call.Args[1].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			q, err := strconv.Unquote(lit.Value)
			must(err)
			queries = append(queries, q)
			return true
		})
	}
	if len(queries) != 1 {
		panic("expected exactly one tail-query string literal; update benchmark after refactor")
	}
	return queries[0]
}

func main() {
	// Exact pre-optimization query at 26d6dd53246ab3bba2a93e7d0be59d43337366bf.
	const baseline = `SELECT COALESCE(MAX(e.sequence), 0)
		FROM runs r LEFT JOIN run_events e ON e.run_id = r.id
		WHERE r.id = ? GROUP BY r.id`
	qs := []string{baseline, currentTailQuery()}
	dir, err := os.MkdirTemp("", "uc-tail-native-")
	must(err)
	defer os.RemoveAll(dir)
	db, err := sql.Open("sqlite3", filepath.Join(dir, "bench.db")+"?_journal_mode=WAL&_foreign_keys=ON&_synchronous=NORMAL")
	must(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	schema, err := os.ReadFile("internal/store/clean_install_baseline.sql")
	must(err)
	_, err = db.Exec(string(schema))
	must(err)
	ver := ""
	must(db.QueryRow("SELECT sqlite_version()").Scan(&ver))
	_, err = db.Exec("INSERT INTO missions(id,goal,profile,scope_json,created_at,updated_at) VALUES('m','fixture','code','{}','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')")
	must(err)
	sizes := []int{0, 1, 100, 10000, 100000}
	tx, err := db.Begin()
	must(err)
	stmt, err := tx.Prepare("INSERT INTO run_events(event_id, version, run_id, mission_id, sequence, type, source, subject_id, payload_json, created_at) VALUES (?, 'v1', ?, 'm', ?, 'fixture', 'test', '', ?, '2026-01-01T00:00:00Z')")
	must(err)
	payload := "{\"test\": \"" + strings.Repeat("x", 512) + "\"}"
	for _, n := range sizes {
		r := fmt.Sprintf("size-%d", n)
		_, err = tx.Exec("INSERT INTO runs(id,mission_id,status,config_json,budget_json,created_at,updated_at) VALUES (?,'m','created','{}','{}','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')", r)
		must(err)
		for i := range n {
			seq := 2*i + 1
			_, err = stmt.Exec(fmt.Sprintf("%s-%d", r, seq), r, seq, payload)
			must(err)
		}
	}
	must(stmt.Close())
	must(tx.Commit())
	ctx := context.Background()
	fmt.Printf("pinned go-sqlite3: SQLite %s; actual QueryRowContext, warmed nine block medians; units: us/call\n", ver)
	fmt.Printf("%11s %15s %15s %12s\n", "event_count", "baseline_us", "candidate_us", "ratio")
	for _, n := range sizes {
		id := fmt.Sprintf("size-%d", n)
		want := max(0, 2*n-1)
		var samples [2][]float64
		for j := range 11 {
			for z := range 2 {
				side := (z + j) % 2
				reps := 300
				if side == 0 && n >= 10000 {
					reps = 7
				}
				start := time.Now()
				for range reps {
					var got int
					must(db.QueryRowContext(ctx, qs[side], id).Scan(&got))
					if got != want {
						panic(fmt.Sprintf("%s = %d != %d", id, got, want))
					}
				}
				took := float64(time.Since(start).Nanoseconds()) / float64(reps*1000)
				if j >= 2 {
					samples[side] = append(samples[side], took)
				}
			}
		}
		slices.Sort(samples[0])
		slices.Sort(samples[1])
		a, b := samples[0][4], samples[1][4]
		fmt.Printf("%11d %15.3f %15.3f %12.2f\n", n, a, b, a/b)
	}
}
