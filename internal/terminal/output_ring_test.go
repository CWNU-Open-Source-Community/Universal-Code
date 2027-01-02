package terminal

import (
	"bytes"
	"fmt"
	"testing"
)

func TestOutputRingWrappedPages(t *testing.T) {
	const size = MaxTerminalOutputBytes
	var ring outputRing
	check := func(cursor uint64, limit int, want string, wantBase, wantNext uint64, wantDropped bool) []byte {
		t.Helper()
		data, base, next, dropped := ring.read(cursor, limit)
		if string(data) != want || (want == "" && data != nil) ||
			base != wantBase || next != wantNext || dropped != wantDropped {
			t.Fatalf("read(%d, %d) = (%q, %d, %d, %t), want (%q, %d, %d, %t)",
				cursor, limit, data, base, next, dropped, want, wantBase, wantNext, wantDropped)
		}
		return data
	}
	check(0, 4, "", 0, 0, false)
	first := []byte("abc")
	ring.append(first)
	first[0] = 'x'
	check(0, 4, "abc", 0, 3, false)
	if cap(ring.data) >= size {
		t.Fatal("small output allocated a full window")
	}

	// Fill the last two slots, then replace the first four bytes.
	buf := bytes.Repeat([]byte("."), size+3)
	ring.append(buf[:size-5])
	ring.append([]byte("UVWXYZ"))
	check(0, 3, "...", 4, 7, false)
	check(1, 3, "...", 4, 7, true)
	check(size+1, 2, "XY", 4, size+3, false)
	check(size+4, 1, "", 4, size+4, false)
	check(size+9, 1, "", 4, size+4, false)
	page := check(size-3, 8, ".UVWXYZ", 4, size+4, false)
	page[0] = '!'
	check(size-3, 1, ".", 4, size-2, false)

	// Cross the physical end again and retain just two previous bytes.
	copy(buf[size-6:], "JKLM")
	ring.append(buf[:size-2])
	check(0, 4, "YZ..", size+2, size+6, false)
	check(2*size-2, 7, "JKLM", size+2, 2*size+2, false)
	if string(page) != "!UVWXYZ" {
		t.Fatal("later writes changed a previously returned page")
	}

	// A single oversized write replaces the wrapped window with its tail.
	copy(buf, "123head")
	copy(buf[len(buf)-4:], "tail")
	ring.append(buf)
	ring.append(nil)
	check(size+2, 4, "head", 2*size+5, 2*size+9, true)
	check(3*size+1, 4, "tail", 2*size+5, 3*size+5, false)
}

func BenchmarkOutputRingAppendFull(b *testing.B) {
	for _, size := range []int{4 << 10, 32 << 10} {
		b.Run(fmt.Sprintf("%dKiB", size>>10), func(b *testing.B) {
			var ring outputRing
			ring.append(make([]byte, MaxTerminalOutputBytes))
			chunk := bytes.Repeat([]byte("x"), size)
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				ring.append(chunk)
			}
		})
	}
}

func BenchmarkOutputRingReadWrapped(b *testing.B) {
	const page = MaxTerminalOutputReadBytes
	var ring outputRing
	ring.append(make([]byte, MaxTerminalOutputBytes))
	ring.append(make([]byte, page/2))
	b.SetBytes(page)
	b.ReportAllocs()
	for b.Loop() {
		ring.read(MaxTerminalOutputBytes-page/2, page)
	}
}
