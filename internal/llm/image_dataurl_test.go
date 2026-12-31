package llm

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestDataURLMatchesLegacyWholeBufferEncoding(t *testing.T) {
	const cut = 16 * 1024
	var sizes = []int{0, 1, 2, 3, 4, 31, 32, 33, 768 - 1, 768, 768 + 1, 6144 - 1, 6144, 6144 + 1, 2*6144 - 1, 2 * 6144, 2*6144 + 1, cut - 2, cut - 1, cut, cut + 1, cut + 2, cut + 3, 3*6144 - 1, 3 * 6144, 3*6144 + 1, 65535, 65536, 65537, MaxImageBytes - 2, MaxImageBytes - 1, MaxImageBytes}
	src := make([]byte, MaxImageBytes)
	for i := range src {
		src[i] = byte(31*i + (i >> 7))
	}
	before := bytes.Clone(src)
	count := 0
	for _, n := range sizes {
		for _, mime := range []string{"image/png", "image/jpeg", "image/gif", "image/webp"} {
			part := ImagePart{MediaType: mime, Data: src[:n]}
			want := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(part.Data)
			if got := imageDataURL(part); got != want {
				t.Fatalf("%s/%d: encoded URL differs from reference", mime, n)
			}
			count++
		}
	}
	if !bytes.Equal(src, before) {
		t.Error("source bytes changed")
	}
	t.Logf("%d cases, including max image size and all padding states", count)
}

func BenchmarkImageDataURLInput(b *testing.B) {
	for _, tc := range []struct {
		name string
		n    int
	}{{"tiny", 93}, {"64KiB", 64 << 10}, {"1MiB", 1 << 20}, {"max", MaxImageBytes}} {
		part := ImagePart{MediaType: "image/png", Data: make([]byte, tc.n)}
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(tc.n))
			b.ReportAllocs()
			for b.Loop() {
				if len(imageDataURL(part)) == 0 {
					b.Fatal("empty URL")
				}
			}
		})
	}
}
