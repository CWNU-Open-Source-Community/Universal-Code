# Image data URL allocation experiment

Scope: local image request preparation, with synthetic local pictures only. Baseline: `26d6dd53246ab3bba2a93e7d0be59d43337366bf`. The patch only changes `imageDataURL`, using the standard Go base64 encoder. Image admission, repeated validation, byte and dimension bounds, diagnostic omission, message and image order, content format, and request layout remain unchanged.

The old encoder creates a complete base64 string and then concatenates the data-URL prefix; with Go 1.26.12, the measured allocations are roughly three times the encoded output size. At 16 KiB and above, the candidate sizes a strings.Builder once and streams encoded bytes to it. Smaller images retain the old code path.

## Reproduce the native regression and offline fixture

Use Go 1.26.12 and the repository's pinned dependencies. In a checkout of the candidate revision, prepare two independent temporary worktrees so that no existing project files are changed.

```sh
set -e
baseline=26d6dd53246ab3bba2a93e7d0be59d43337366bf
candidate=$(git rev-parse HEAD)
tmp=$(mktemp -d)
git worktree add --detach "$tmp/base" "$baseline"
git worktree add --detach "$tmp/candidate" "$candidate"

testfile=internal/llm/image_dataurl_test.go
cp "$tmp/candidate/$testfile" "$tmp/base/$testfile"
probe="$tmp/candidate/docs/testing/evidence/image-request-allocation/probe.go.txt"
for dir in base candidate; do
  cp "$probe" "$tmp/$dir/internal/llm/dot_offline_image_probe_test.go"
  mkdir -p "$tmp/wire-$dir"
  (
    cd "$tmp/$dir"
    GOTOOLCHAIN=local GOMAXPROCS=1 go test -mod=readonly -p=1 \
      -c -o "$tmp/$dir.test" ./internal/llm
    "$tmp/$dir.test" -test.v \
      -test.run '^(TestDataURLMatchesLegacyWholeBufferEncoding|TestImageNativeWirePayloadsPreserveBytesAndToolPairs|TestImageUnsupportedUnknownAndInvalidNeverCallProvider|TestImageDiagnosticOmissionCopyAndBudget)$'
    env -u UC_TIME UC_WIRE_OUT="$tmp/wire-$dir" \
      "$tmp/$dir.test" -test.run '^TestUCProbeImage$' -test.v
  ) > "$tmp/$dir-correctness.log"
done
diff -r "$tmp/wire-base" "$tmp/wire-candidate"
test "$(find "$tmp/wire-base" -type f | wc -l)" -eq 20
```

The [offline probe](evidence/image-request-allocation/probe.go.txt) uses the real Chat Completions and Responses request preparation and payload serialization methods, a stub runtime, and no model invocation. The 20 cases cover two adapters × stream on/off × five fixtures (text only, 93-byte PNG, 984,060-byte PNG, 219,165-byte JPEG and both large pictures). The diff must be empty. The 128 separate boundary cases cover maximum image size, all final padding states and checking that source bytes remain unchanged. The existing four-protocol image regression suite uses only localhost.

The measured binaries were built from the same production/test files now in this PR: SHA-256 `6567e1a5b74cacc2e18b62b40fa160c3cb9c2de19933ed3ad5a8924c4e26138c` (image.go), `6bdb8b9484ba698544031cd9dca0aefba1eec930fc168ad14b18d5b47b4f8729` (image_dataurl_test.go). Two separate fresh native compile/verify passes during development confirmed 20/20 direct full-body equality and all four regression groups.

## Reproduce the two measured benchmarks

Use the above binaries. On Linux select any allowed CPU for each series; this rerun used CPU 7 for the helper and CPU 8 for the full local preparation. Change the values to allowed IDs on your machine; alternatively omit taskset if affinity is unavailable. Repeated whole-process samples deliberately alternate which binary runs first. Each series has seven baseline/candidate pairs. The complete data-URL benchmark is the ordinary native Go benchmark; the full preparation probe logs **wall-clock elapsed** and allocated counters, not process CPU. Both avoid provider/network calls. In the captured rerun the two series ran concurrently on the two separate pinned CPUs; the commands below may be run sequentially. Allocations are the result of interest, not timing under shared machine contention.

```sh
helper_cpu=7
request_cpu=8
export GOMAXPROCS=1 GOMEMLIMIT=220MiB
unset UC_WIRE_OUT UC_TIME
mkdir -p "$tmp/helper-paired" "$tmp/final-paired"
for n in 0 1 2 3 4 5 6; do
  if [ $((n % 2)) -eq 0 ]; then order="base candidate"
  else order="candidate base"
  fi
  for v in $order; do
    taskset -c "$helper_cpu" "$tmp/$v.test" \
      -test.run '^$' -test.bench '^BenchmarkImageDataURLInput$' \
      -test.benchmem -test.benchtime=120ms -test.count=1 \
      > "$tmp/helper-paired/$n-$v.log"
  done
  for v in $order; do
    UC_TIME=1 taskset -c "$request_cpu" "$tmp/$v.test" \
      -test.run '^TestUCProbeImage$' -test.v \
      > "$tmp/final-paired/$n-$v.log"
  done
done
```

The captured [196 measurement rows](evidence/image-request-allocation/paired-measurements.csv) include eight helper and twenty full-request results per pair (four helper or ten request cases per revision). They preserve actual elapsed time and allocation measurements from the rerun, including negative controls. Each reported allocation median below is over seven rounds for its own revision. The percentage is computed from those two medians; it is not a paired time ratio. An example to summarize the archived CSV:

```sh
python3 - "$tmp/candidate/docs/testing/evidence/image-request-allocation/paired-measurements.csv" <<'PY'
import csv, statistics, sys
from collections import defaultdict
rows = defaultdict(list)
with open(sys.argv[1], newline="") as src:
    for row in csv.DictReader(src):
        key = (row["route"], row["fixture"], row["revision"])
        rows[key].append(int(row["allocated_bytes_per_call"]))
for (route, fixture, revision) in sorted(rows):
    assert len(rows[(route, fixture, revision)]) == 7
    if revision == "base":
        base = statistics.median(rows[(route, fixture, "base")])
        candidate = statistics.median(rows[(route, fixture, "candidate")])
        print(route, fixture, base, candidate)
PY
```

### Measured allocations: data URL only

Linux/amd64, Go 1.26.12.

| Helper input | B/op baseline | B/op candidate | Reduction |
| --- | ---: | ---: | ---: |
| 93 B | 416 | 416 | 0.0% |
| 64 KiB | 270,336 | 91,296 | 66.2% |
| 1 MiB | 4,202,496 | 1,402,016 | 66.6% |
| 5 MiB | 20,987,904 | 6,997,152 | 66.7% |

### Measured allocations: actual local preparation and payload serialization

The test binaries execute the benchmark fixture against the two different source revisions. B/call is computed from the delta of runtime.MemStats.TotalAlloc divided by the number of calls. For the full preparation probe, pool/GC bookkeeping can affect the allocation counters, so exact B/call varies between runs and is not an invariant.

| Adapter and fixture | B/call baseline | B/call candidate | Reduction |
| --- | ---: | ---: | ---: |
| Chat, text only | 7,779 | 7,779 | 0.0% |
| Chat, 93 B PNG | 120,518 | 120,517 | 0.0% |
| Chat, 984,060 B PNG | 13,795,181 | 9,344,355 | 32.3% |
| Chat, 219,165 B JPEG | 3,127,135 | 2,538,452 | 18.8% |
| Chat, 1,203,225 B mixed pictures | 18,731,827 | 11,842,432 | 36.8% |
| Responses, text only | 11,585 | 11,585 | 0.0% |
| Responses, 93 B PNG | 125,083 | 125,083 | 0.0% |
| Responses, 984,060 B PNG | 10,996,755 | 8,030,066 | 27.0% |
| Responses, 219,165 B JPEG | 2,836,956 | 2,248,261 | 20.8% |
| Responses, 1,203,225 B mixed pictures | 14,581,636 | 11,356,254 | 22.1% |

In this rerun, the mixed picture fixture saved roughly 37% and 22% in allocated bytes respectively. The pure helper saved about two thirds for a 1 MiB input. Text-only and tiny PNG controls are effectively unchanged. Raw elapsed timing is supplied for transparency, but individual rounds differ and some candidate runs are slower; no measured CPU or stable latency benefit is asserted. This benchmark measures allocated bytes, not peak RSS, total machine memory, model throughput, model cache hits, network time, or paid provider results.
