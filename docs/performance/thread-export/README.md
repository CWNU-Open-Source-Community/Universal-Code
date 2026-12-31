# Thread export truncation probes

This change addresses the three `truncated` flags in `Store.ExportThread`, not the page queries or ordinary conversation processing. The export reads up to 1,000 rows per bulk section; previously it then counted **all** rows in each section to produce a Boolean.

- For messages and Thread events (where the page is read first), an `EXISTS` subquery skips only the number of rows that were actually returned and asks whether one more exists. `UNION ALL` retains the two existing message sources and their row multiplicity.
- For Run audit events (where the count is read first), count only the first 1,001 matching rows. For every possible returned page length `n <= 1000`, `min(total, 1001) > n` is identical to `total > n`. Keeping that observation before the page preserves the existing statement order even if another connection writes between them.

There is no schema or migration change, no extra index/write overhead, no change to the page ordering, filters, projection or section cap. The probes select constants instead of additional serialized payloads. This does **not** make the entire export bounded in O(1,000): the same page joins, sorts, binding/metadata reads and filter costs remain. The export is not newly made an atomic snapshot.

## Observed native results

Baseline: main `26d6dd53246ab3bba2a93e7d0be59d43337366bf`. Candidate: exactly the production diff in `internal/store/threads.go` in this change. Dot Linux amd64, Go 1.26.12, Go sqlite3 driver v1.14.55 / SQLite 3.55.0.

The fixture opens a real freshly migrated scratch UC SQLite database, creates an ordinary local Thread and an ended Run through the application services, then inserts 64 short synthetic operator messages, 64 synthetic Thread events (66 including lifecycle events), and increasing Run audit history: 32, 1,000, 1,001, 10,000 and 100,000 rows. There are no actual model calls, external jobs, devices or user data. Compare both native exports in the same database, ignoring only the generated ExportedAt timestamp. All five sizes produced identical full structures.

Nine interleaved paired samples per size (two exports per arm per sample), alternating which algorithm runs first. Four independent runs gave the following whole Store.ExportThread measurements at 100,000 audit events:

| Run | Baseline median (ms) | Candidate median (ms) | Median of paired time ratios | Candidate faster |
|---:|---:|---:|---:|---:|
| 1 | 9.0645 | 3.8472 | 0.4239 | 9/9 |
| 2 | 8.9977 | 5.1644 | 0.5591 | 9/9 |
| 3 | 11.6755 | 5.6098 | 0.4629 | 9/9 |
| 4 | 10.9341 | 5.6355 | 0.4591 | 9/9 |

Paired medians at 100,000 imply a 44–58% reduction in this local native entry point. Controls: 10,000 rows 24/36 wins, 32 rows 17/36, 1,000 rows 17/36, 1,001 rows 11/36. Small histories can be slower; no short-history speedup is claimed. This does not measure HTTP transport, desktop rendering, agent execution or a production traffic distribution.

## Reproduction and regression

On the candidate checkout, the ordinary focused tests can be run without network services:

```sh
go test ./internal/store -run '^(TestThreadExportMessageThresholdMatchesFullCount|TestThreadExportAuditObservationSaturatesAtOneExtraRow|TestThreadExportBoundsBulkSectionsAndReportsTruncation|TestThreadLifecycleAndExportNeverOrphanHistory)$'
```

For the exact local timing experiment, use a disposable **candidate** checkout. Copy [study_test.go.txt](study_test.go.txt) to `internal/store/thread_export_performance_study_test.go` in that checkout. The reproduction keeps the three legacy functions verbatim from the pinned base (renamed only to avoid colliding with current methods), and exercises the same real Store entry point on both versions. It also checks mixed message sources, compacted rows, session/run binding mismatches, unrelated threads, missing threads and a cancelled context. It is deliberately outside ordinary builds to avoid carrying duplicate export implementation and timing-sensitive workloads in CI.

```sh
cp docs/performance/thread-export/study_test.go.txt internal/store/thread_export_performance_study_test.go
go test ./internal/store -run '^TestStudyThreadExportPair$' -count=4 -v
```

It uses Go testing's temporary database/workspace directories, not the default UC database or any existing agent. If a constrained compiler runs out of memory, the measured Linux run used `GOTOOLCHAIN=local GOMAXPROCS=2 GOGC=25` with `-p=1 -vet=off -gcflags='github.com/CWNU-Open-Source-Community/Universal-Code/internal/store=-c=1 -l'`. The timing results are illustrative observations, not CI assertions; the new tests assert exact result and threshold behavior, never timings. No broad all-platform performance claim.
