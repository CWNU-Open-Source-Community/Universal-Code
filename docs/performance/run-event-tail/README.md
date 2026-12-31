# Run-event tail lookup benchmark

`LatestRunEventSequence` is used by Run activity, TUI and bounded event
exports. The old lookup aggregated every event for the requested Run. The
existing `(run_id, sequence)` index is sufficient to seek the last entry;
neither a migration nor an application-maintained watermark is required.
Keep the owning Run as the outer row so an existing empty ledger still
returns zero and an unknown Run still returns `sql.ErrNoRows`.

## Reproduce

From the repository root, with the repository's Go version, C compiler and
locked dependencies available (tested on Linux):

```sh
CGO_ENABLED=1 GOTOOLCHAIN=local GOMAXPROCS=1 go run -p=1 docs/performance/run-event-tail/main.go
go test ./internal/store -run '^(TestRunEventTailLedgerBoundaries|TestSQLiteReadPagesUseStableOffsetsAndBoundedMetadataQueries)$' -count=1
```

The independent benchmark compiles the actual pinned `go-sqlite3` driver
without building the entire Store package. It copies the old SQL from
`26d6dd53246ab3bba2a93e7d0be59d43337366bf` and extracts the current single
SQL literal from `LatestRunEventSequence` using Go's parser. It executes both
against the complete shipping clean-install schema in a temporary file
(WAL, normal synchronous setting), using independent Runs, sparse sequences
and 524-byte synthetic payloads. Both queries must return the expected tail
on every measured call. The results are medians of nine alternating batches
after two warm-up batches; the larger baseline batches use fewer calls to
keep the experiment short. The data is not taken from a real task.

## Results

Both local runs used `github.com/mattn/go-sqlite3 v1.14.55`, SQLite 3.55.0,
Go 1.26.12. Values in microseconds per query (including Go driver overhead):

| Events in selected Run | First: baseline → changed | Repeat (checked-in benchmark): baseline → changed |
| ---: | ---: | ---: |
| 0 | 16.120 → 14.626 | 13.574 → 10.373 |
| 1 | 14.376 → 16.116 | 15.083 → 14.653 |
| 100 | 24.514 → 13.434 | 25.636 → 14.325 |
| 10,000 | 2,211.889 → 14.415 | 1,041.767 → 15.133 |
| 100,000 | 11,706.485 → 14.206 | 8,893.111 → 11.414 |

The 100,000-event tail query was about 824× faster in the first run and
779× in the repeat. The single-event negative control shows no consistent
benefit. These are warmed, synthetic statement latency measurements,
not end-to-end task acceleration; absolute times will vary with hardware,
cache state and contention. No claim is made about payload transfer or
rendering performance.

The new Store test checks distinct Runs, gaps and non-sorted insertions,
an empty ledger, an unknown Run, ID normalization and continuation
pagination. The existing bounded-metadata test was also run. The initial
standard local compilation was killed by the environment; the low-memory
retry successfully compiled and ran both tests (2.592 s reported package
time), with vet disabled and inlining/compile concurrency reduced:

```sh
GOTOOLCHAIN=local GOPROXY=off GOMAXPROCS=1 GOMEMLIMIT=390MiB GOGC=45 \
  go test -p=1 -vet=off \
  '-gcflags=github.com/CWNU-Open-Source-Community/Universal-Code/internal/store=-c=1 -l' \
  ./internal/store -run '^(TestRunEventTailLedgerBoundaries|TestSQLiteReadPagesUseStableOffsetsAndBoundedMetadataQueries)$' -count=1 -v
```

Full CI should still run before integration.
