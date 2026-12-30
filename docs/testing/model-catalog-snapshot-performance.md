# Saved model catalog snapshot performance

## Scope and algorithm

The settings availability endpoint (`GET /api/v1/models`) uses
`modelregistry.Registry.Snapshot`. Disabled/unconfigured custom providers
retain their saved harness descriptions without a registered live provider.
When a live lookup fails, Snapshot previously searched that provider's
metadata slice from the beginning for each model. With H saved harnesses
and Q fallback lookups, the fallback can cost O(H × Q) comparisons. An
unconditional copy of the harness slice also allocated memory even if no
fallback was needed.

Each snapshot now reads the existing slice while the registry read lock is
held; it still allocates independent output slices. An index (names to the
first matching slice position) is built only once, after the cumulative
linear comparisons consume a slice's worth of work. A crossing lookup can
cost up to another slice traversal. Small H ≤ 8 stays linear, and no index
is allocated if all live lookups succeed. For large H the fallback now does
O(H + Q) expected work with O(H) optional temporary map space. This is the
fallback lookup bound, not a claim about every part of the endpoint.

First occurrence wins even if there are duplicate saved descriptions.
Missing entries remain missing; returned order and duplicate model
occurrences are preserved. The existing live-profile lookup remains first,
and qualification annotations are applied as previously. The index is
snapshot-local; it does not cache qualification or network results, change
settings, or introduce a new invalidation policy.

## Offline benchmark

Go 1.26.12 linux/amd64, synthetic disabled-provider metadata constructed by
the ordinary registry registration method. For registered controls, the
fixture selects the local mock router. No live provider calls or credentials
are required. All runs below are for the actual Go Snapshot method, not just
a microbenchmark of the helper or an HTTP/rendering measurement.

Baseline: `26d6dd53246ab3bba2a93e7d0be59d43337366bf`. Candidate: this
production patch. With the same portable benchmark fixture built against
each checkout, seven batches alternated baseline/candidate execution order,
shuffled the fixture order with deterministic seeds, and ran with one Go
logical processor and a 100 ms per-fixture target. Measurements from the
shared development machine (other workloads could run):

| Fixture | Baseline ns/op median | Candidate ns/op median | Paired time ratio median | Candidate faster | Baseline B/op | Candidate B/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 disabled × 1 model | 19,279 | 16,326 | 0.8792 | 5/7 | 4,976 | 4,784 |
| 1 disabled × 8 | 44,052 | 21,173 | 0.7546 | 7/7 | 10,128 | 8,592 |
| 1 disabled × 128 | 192,811 | 158,483 | 0.9070 | 5/7 | 98,708 | 80,747 |
| 8 disabled × 128 | 2,635,279 | 1,376,739 | 0.7809 | 5/7 | 761,576 | 617,889 |
| 64 disabled × 128 | 24,476,632 | 12,134,856 | 0.7691 | 6/7 | 6,063,472 | 4,913,980 |
| 1 registered × 1 | 14,460 | 14,779 | 1.0221 | 3/7 | 5,136 | 4,944 |
| 1 registered × 128 | 247,686 | 191,566 | 0.7915 | 5/7 | 119,184 | 94,608 |

Paired ratios are medians of candidate/base in each batch, not ratios of
independent medians. 64 × 128 is a synthetic capacity-pressure case, not
typical usage. Allocation counts for one disabled × 128 were 820 → 823;
eight × 128, 6,217 → 6,241. Optional maps can create additional allocations
while allocating fewer total bytes. Registered 1-model latency is a
negative control; no consistent speedup is claimed for small or live
catalogs.

An earlier same-production-patch investigation used 13 paired, shuffled
in-process measurements against the exact original Snapshot, with
process CPU (user + system) measured on Linux. It found paired CPU ratios
0.7233 (13/13 faster), 0.7290 (12/13), and 0.6993 (12/13) for 1, 8,
and 64 disabled providers × 128 models respectively. A simpler linear
field-by-index variant which only removed the slice copy remained slower
than the indexed candidate in 13/13 of the 64-provider comparisons
(paired CPU ratio 0.8291). In that earlier investigation a single disabled
model was around 7% slower by paired CPU; the separate portable benchmark
did not reproduce that direction. These are local measurements with
trial-to-trial variability, not guarantees for ordinary settings,
end-to-end application speed, cache hit rate, or model execution.

## Reproduce and test

Use two **isolated** checkouts, the exact baseline above and the candidate,
with the same Go toolchain and dependency versions. Copy only the
benchmark fixture `internal/modelregistry/snapshot_catalog_benchmark_test.go`
from candidate into the isolated baseline (it deliberately uses only
existing APIs and is independent of the new helper). In each checkout:

```sh
GOMAXPROCS=1 go test ./internal/modelregistry -run '^$' \
  -bench '^BenchmarkCatalogSnapshotFallback$' -benchmem \
  -benchtime=100ms -count=7 -cpu=1
```

For pairwise measurements, alternate the checkout order each batch, run
each benchmark subcase once (select with an anchored slash-separated
`-bench` expression), and use the same case order for both variants. The
portable benchmark includes fixture construction before `b.Loop()` and
therefore measures snapshot work rather than registration.

On the candidate, run the focused tests:

```sh
go test ./internal/modelregistry -run '^(TestSnapshotHarnessFallback|TestCatalogSnapshot)' -count=1
```

The new deterministic tests exercise 114,000 fallback-reference lookups,
2,200 model/harness projections against a linear reference with reordered,
missing and duplicate saved metadata, indexed-first-wins and tiny-catalog
behavior, and detached output. Five existing registry regression tests also
passed locally, with default Go vet enabled. Broader repository CI remains
required; there was no packaged desktop or actual external-model test.
