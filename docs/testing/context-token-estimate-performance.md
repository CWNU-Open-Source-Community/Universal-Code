# Context token-estimation performance

This measurement covers a pure Go input-budget heuristic, not a model tokenizer.
It does not change the estimate, the number of model tokens requested, context
selection or the wire format. No external model/provider was invoked or timed.

## What changes

The application calls `estimateModelRequestTokens` from
`constrainRequestToModelWindow`, scanning message text, tool schemas, arguments,
and tool results. The previous estimator scanned for an ASCII span, called
`strings.Fields`, then discarded its allocated slice after obtaining its length.
Multilingual text repeatedly incurred these allocations and decoded runes only
to count their byte widths. The new estimator counts field transitions and
non-ASCII bytes directly. Each ASCII run still costs the greater of its field
count and rounded-up byte length / 4; non-ASCII runs still cost one per byte.
All six ASCII whitespace bytes, Unicode spaces, and invalid UTF-8 retain their
previous accounting. Both algorithms use linear time; the new scan uses
constant auxiliary space and no heap allocation.

## Local benchmarks

Baseline commit: `26d6dd53246ab3bba2a93e7d0be59d43337366bf`. Candidate used
the same checked-out code, test fixtures and exact Go 1.26.12 toolchain
as the baseline, changing only the estimator. Linux amd64, shared AMD EPYC
9V74 host; one logical CPU (affinity 8), five interleaved A/B and B/A blocks.
The host was under concurrent load. Values below are medians, not a prediction
of end-to-end performance.

| Fixture | Baseline ns/op | Candidate ns/op | Baseline B/op | Candidate B/op | Baseline allocs/op | Candidate allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Planner: empty history (negative control) | 5,149 | 5,755 | 1,840 | 1,520 | 20 | 14 |
| Planner: 32 turns / 130 messages, all history kept | 559,821 | 362,119 | 144,944 | 19,698 | 1,397 | 15 |
| Planner: same fixture, input cap 24,000 | 1,685,966 | 683,324 | 270,256 | 19,762 | 2,780 | 16 |
| Estimator: empty string | 5.477 | 5.815 | 0 | 0 | 0 | 0 |
| Estimator: role | 183.5 | 46.35 | 16 | 0 | 1 | 0 |
| Estimator: ASCII report | 176,666 | 92,968 | 32,768 | 0 | 1 | 0 |
| Estimator: mixed Chinese / ASCII report | 175,919 | 44,999 | 12,288 | 0 | 768 | 0 |
| Estimator: all CJK | 106,190 | 41,963 | 0 | 0 | 0 | 0 |
| Estimator: compact JSON | 62,246 | 39,932 | 16 | 0 | 1 | 0 |

The two long-history planner fixtures were 1.55x and 2.47x faster in this
particular run, with 86.4% and 92.7% lower allocated bytes respectively. Short
requests did not demonstrate a time improvement. Long history cap 24,000
caused exactly 51 eligible messages to be omitted in both versions. These
fixtures are synthetic bilingual project notes and tool receipts, not actual
production conversations. They measure local CPU work and transient allocation
only. They do not establish provider cache hits, billing, tokens/s, or user
latency.

## Reproduction

Use the project-pinned Go release, and make two independent checkouts. The
candidate revision is the reviewed commit containing this file. From its
checkout, create a separate baseline worktree and copy **only** the two
benchmark / test files into it (never copy the changed estimator). Replace
`/path/to/uc-base` with an unused path.

```sh
git worktree add --detach /path/to/uc-base 26d6dd53246ab3bba2a93e7d0be59d43337366bf
cp internal/contextmgr/estimate_tokens_test.go /path/to/uc-base/internal/contextmgr/
cp internal/application/model_context_window_benchmark_test.go /path/to/uc-base/internal/application/
```

Run the following in each checkout:

```sh
go test -count=1 ./internal/contextmgr
go test -run '^$' -bench '^BenchmarkEstimateTokenInputs$' -cpu=1 -count=5 -benchtime=120ms -benchmem ./internal/contextmgr
(
  cd internal/application
  go test -count=1 model_context_window.go model_context_window_test.go model_context_window_benchmark_test.go
  go test -run '^$' -bench '^BenchmarkRequestContextPlanning$' -cpu=1 -count=5 -benchtime=180ms -benchmem model_context_window.go model_context_window_benchmark_test.go
)
```

The reported run compiled separate native test executables (`go test -c -o`
with the same package/file-list arguments), selected one CPU using `taskset`,
set GOMAXPROCS=1, and alternated which executable ran first for each of five
blocks. Each executable used `-test.run '^$'`, `-test.cpu 1`,
`-test.benchmem`, and the corresponding benchmark selector and duration above.
The dependencies were resolved from the official Go module proxy and verified
by go.sum before using GOPROXY=off for tests. Compare medians with repeated
consistent local runs; allocator counts are more robust than shared-host timings.

## Correctness checks

The independent reference test compares the new estimator against the previous
heuristic across all 65,536 adjacent byte pairs, 1,000 deterministic random
byte strings, and multilingual, control-byte and long-text examples.
Full contextmgr tests and focused window-planning tests run against both
versions. An additional offline diagnostic compared 21 JSON-serialized Go
request / plan / error outcomes for 0, 1, and 32 turns, including the exact
input boundary and one token on either side: all pairs were byte-identical.
The committed application regression also checks baseline token estimates,
omission counts, retained message content/order, tool specs and metadata.
Five existing session regression tests (mock provider/in-memory store) cover
short history, automatic compaction, crash recovery, ownership and protected
operator source. Full CI is separate; this report does not claim full-platform
coverage.
