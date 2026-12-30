# Plain-text diff preview: compact Myers history

The repository change preview first projects text, then calls the pure
`lineEdits` and `renderLinePatch` functions. This change affects only the
history representation inside `myersLines`, not Git/file I/O, text projection,
the generated edit order, or preview limits.

At completed depth `d`, only the diagonals `-d,-d+2,...,d` can be read during
backtracking. Previously the implementation cloned a live frontier of
`2*limit+3` integers at every completed depth. The compact trace copies
`d+1` such integers. For a successful edit distance `D`, this means
`D*(D+1)/2` stored integer cells rather than `D*(2*limit+3)`. The live
frontier, limits (1,024 edit distance / 2,000,000 operations), forward recurrence,
tie break, and cancellation checkpoints are unchanged. No wire or storage
format changes.

## Reproduce

Use the repository's Go version (1.26.12). The benchmark deliberately includes
both line calculation and bounded rendering; it compares production with the
frozen full-width function from main at
`26d6dd53246ab3bba2a93e7d0be59d43337366bf` using the same helpers. All inputs
are synthetic ordinary text, not customer data. It does not benchmark disk
reads, actual Git operations, projection, UI painting, model calls, or
end-to-end task latency.

```sh
go test ./internal/repository -run '^(TestCompactLineTrace|TestDiffLargeFileSmallDistantChanges|TestDiffPreviewTruncationKeepsFullCounts|TestRenderedLinePatchPassesGitApplyCheck|TestDiffLineBudgetAndCancellationAreExplicit|TestLineEditsRoundTripAndMinimalCounts)' -count=1
for round in 1 2 3 4 5 6 7; do
  UC_DIFF_BENCH_REVERSE=$((round % 2)) GOMAXPROCS=1 go test ./internal/repository \
    -run '^$' -bench '^BenchmarkCompactLineTracePipeline$' \
    -cpu=1 -benchtime=100ms -count=1 -benchmem
done
```

## Observed local measurements

Seven paired runs with reversed variant order on Linux amd64, Intel Xeon
Platinum 8573C, Go 1.26.12. The isolated stdlib-only harness used the exact
candidate `diff_lines.go`, the same proposed Go test/benchmark, the unchanged
`boundPatch` helper, and the repository's 256 KiB preview cap. Allocator totals
are median bytes per operation, **not** peak RSS. Time is a median of paired
compact/original ratios (lower is better), not a ratio of separate timed
medians. Multiple agents shared the machine; small workloads are noisy.

| Synthetic input | Original B/op | Compact B/op | Reduction | Paired time ratio | Faster pairs |
| --- | ---: | ---: | ---: | ---: | ---: |
| tiny | 656 | 656 | 0.0% | 0.957 | 4/7 |
| sparse2 | 1,217,553 | 1,143,907 | 6.0% | 0.946 | 4/7 |
| sparse32 | 2,357,296 | 1,194,715 | 49.3% | 0.864 | 7/7 |
| spanning200 | 8,755,131 | 2,061,847 | 76.4% | 0.468 | 7/7 |
| dense500 | 20,130,251 | 5,972,174 | 70.3% | 0.665 | 7/7 |
| distanceReject | 19,113,248 | 4,700,440 | 75.4% | 0.614 | 7/7 |
| disjoint | 2,955,520 | 2,955,512 | 0.0% | 0.918 | 6/7 |
| identical | 368,640 | 368,640 | 0.0% | 0.875 | 6/7 |

The target fixtures contain 5,000 ordinary lines with 2, 32, 200 or 500
scattered replacements. The distance-rejected fixture has 2,000 reverse-order
lines and deliberately returns incomplete in both versions (no rendering).
Identical, disjoint, and a three-line single change exercise non-Myers paths
with no material allocation difference; their timing is not an optimization
claim. Neither local measurements nor the algorithm imply speedups for every
diff or for an entire UC session.

## Behavioral validation

The differential test checks the exact slice of edit kinds and line content,
the return status, cancellation-check count and rendered output at two preview
limits, not just whether the texts replay. It exercises 14,641 sequence pairs,
12,000 deterministic random pairs with duplicates, CRLF, Unicode and missing
terminal newline, 500 cancellation probes, plus sparse/dense and edit-distance
boundary fixtures. The existing line-difference test verifies minimal edit
distance against a separate LCS oracle. A native already-canceled context is
also covered. The main forward loop retains its existing work-accounting and
distance checks verbatim.
