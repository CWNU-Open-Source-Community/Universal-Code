# Image data URL allocation experiment

Scope: local image request preparation, with synthetic local pictures only. Baseline is `26d6dd53246ab3bba2a93e7d0be59d43337366bf`. The patch only changes `imageDataURL` and uses the standard Go base64 encoder. Image admission, repeated validation, byte and dimension bounds, diagnostic omission, message and image order, content format, and request layout remain unchanged.

The old encoder first creates the complete base64 string and then concatenates the data-URL prefix; with Go 1.26.12 this allocates roughly three copies of the encoded length. For inputs of at least 16 KiB, pre-sizing a strings.Builder and streaming to it avoids the full-size intermediates. The previous code is retained for smaller inputs because there is little to gain for tiny images.

## Reproduction: native Go benchmark and regression

Use Go 1.26.12 and the repository's pinned dependencies. Run from an existing checkout of the candidate revision. Keep the comparison in two new detached worktrees, not in the working project.

```sh
baseline=26d6dd53246ab3bba2a93e7d0be59d43337366bf
candidate=$(git rev-parse HEAD)
tmp=$(mktemp -d)
git worktree add --detach "$tmp/base" "$baseline"
git worktree add --detach "$tmp/candidate" "$candidate"
cp "$tmp/candidate/internal/llm/image_dataurl_test.go" "$tmp/base/internal/llm/"
for dir in base candidate; do
  (
    cd "$tmp/$dir" &&
    GOTOOLCHAIN=local GOMAXPROCS=1 go test -mod=readonly -p=1 ./internal/llm \
      -run '^(TestDataURLMatchesLegacyWholeBufferEncoding|TestImageNativeWirePayloadsPreserveBytesAndToolPairs|TestImageUnsupportedUnknownAndInvalidNeverCallProvider|TestImageDiagnosticOmissionCopyAndBudget)$' \
      -count=1 &&
    GOTOOLCHAIN=local GOMAXPROCS=1 go test -mod=readonly -p=1 ./internal/llm \
      -run '^$' -bench '^BenchmarkImageDataURLInput$' -benchmem -benchtime=250ms -count=7
  ) > "$tmp/$dir.log" || exit
done
```

These regression tests use only local fixtures; the existing four-protocol network tests use localhost. The benchmark itself only encodes deterministic local byte buffers. It reports allocated bytes, not peak memory or actual provider latency.

## Reproduction: final wire-body equality and request-preparation timing

A snapshot of the offline request probe is available as [probe.go.txt](evidence/image-request-allocation/probe.go.txt). This is intentionally not part of the compiled repository. It runs the real Chat Completions and Responses request-preparation and payload serialization methods, with a stub runtime and no model invocation. The 20 cases are two adapters × stream on/off × five fixtures (text only, 93-byte PNG, 984,060-byte PNG, 219,165-byte JPEG and both large pictures). Using the same temporary worktrees:

```sh
probe="$tmp/candidate/docs/testing/evidence/image-request-allocation/probe.go.txt"
for dir in base candidate; do
  mkdir -p "$tmp/wire-$dir"
  cp "$probe" "$tmp/$dir/internal/llm/dot_offline_image_probe_test.go"
  (
    cd "$tmp/$dir" &&
    UC_WIRE_OUT="$tmp/wire-$dir" UC_TIME=1 GOTOOLCHAIN=local GOMAXPROCS=1 \
      go test -mod=readonly -p=1 -v ./internal/llm -run '^TestUCProbeImage$' -count=1
  ) > "$tmp/$dir-wire.log" || exit
done
diff -r "$tmp/wire-base" "$tmp/wire-candidate"
```

The diff must be empty and there must be exactly 20 pairs. These files contain generated fixture images only. The elapsed time and allocation counters in the optional timing section are supplemental; alternating run order over repeated batches is important under contention.

## Measured results

Linux/amd64, Go 1.26.12; seven interleaved helper-only batches. The standard-library implementation was chosen over manual scratch-buffer encoding for maintenance simplicity.

| Helper input size | Allocated bytes/op (baseline → candidate) | Median elapsed time |
| --- | ---: | ---: |
| 100 B | 448 → 448 | 0.240 → 0.252 μs |
| 8 KiB | 36,864 → 36,864 | 10.23 → 10.97 μs |
| 64 KiB | 270,336 → 91,296 | 78.79 → 67.18 μs |
| 1 MiB | 4,202,496 → 1,402,016 | 1.538 → 1.029 ms |
| 5 MiB (maximum) | 20,987,904 → 6,997,152 | 9.507 → 5.444 ms |

The benchmark did not find evidence of meaningful small-input improvement. Both tiny inputs follow the original branch; their allocations are unchanged.

A separate same-process test alternated the old encoding and the candidate for each case, with a single CPU affinity, GOMAXPROCS=1, GOGC=100, GOMEMLIMIT=512MiB, explicit GC plus warmups per pair. It measured process CPU (user + system, not elapsed/network time) and TotalAlloc delta/call over seven pairs through the full local request preparation/serialization path. Here are the independent medians and the paired-median CPU ratio (less than 1 is faster).

| Adapter/fixture | CPU ms baseline → candidate | Paired CPU ratio | Allocated B/call baseline → candidate |
| --- | ---: | ---: | ---: |
| Chat, text | 0.013 → 0.013 | 1.0859 | 7,776 → 7,776 |
| Chat, 93 B PNG | 0.038 → 0.044 | 1.0792 | 120,497 → 120,497 |
| Chat, 984,060 B PNG | 31.126 → 29.962 | 0.9662 | 14,289,862 → 9,674,192 |
| Chat, 219,165 B JPEG | 25.357 → 25.180 | 0.9968 | 3,127,198 → 2,538,479 |
| Chat, mixed large pictures | 58.599 → 55.079 | 0.9413 | 17,853,452 → 11,842,372 |
| Responses, text | 0.013 → 0.013 | 0.9772 | 11,584 → 11,584 |
| Responses, 93 B PNG | 0.043 → 0.041 | 1.0086 | 125,077 → 125,078 |
| Responses, 984,060 B PNG | 23.241 → 22.215 | 0.9582 | 10,666,819 → 8,030,078 |
| Responses, 219,165 B JPEG | 23.314 → 23.358 | 0.9939 | 2,836,974 → 2,248,262 |
| Responses, mixed large pictures | 48.108 → 46.126 | 0.9588 | 15,324,434 → 10,241,989 |

The mixed fixture uses 1,203,225 source image bytes. Its local preparation allocations fell by about one third, with paired CPU improvement of about 5.9% and 4.1%. JPEG timings were inconclusive. In a separate seven-round whole-binary wall-clock test, times fluctuated and some candidate runs were slower; allocation savings remained visible. No universal latency improvement is claimed.

Correctness checks on the fixed baseline included 15,128 stand-alone encoder comparisons, 128 boundary and MIME combinations on the actual production helper including source immutability, 20/20 direct final-body byte comparisons, and the existing three native image regression groups. The evidence includes the alternative manual encoder as a control, whole-binary timings, and the same-process fixture results. This is not a claim of increased cache hit rate, model throughput, network performance, or peak RSS savings.

The measured final image.go and regression test match SHA-256 `6567e1a5b74cacc2e18b62b40fa160c3cb9c2de19933ed3ad5a8924c4e26138c` and `6bdb8b9484ba698544031cd9dca0aefba1eec930fc168ad14b18d5b47b4f8729`, respectively; the small original implementation/test patch was saved with SHA-256 `d538298c2cb8b9887c13f524abeba2343bfab001fa323106837ea12377d550a2`.
