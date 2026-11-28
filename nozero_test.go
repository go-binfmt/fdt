package fdt

import (
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// dirtyAlloc stands in for noZeroBytes with the worst case it can meet: memory
// full of old data.
func dirtyAlloc(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = 0xAA
	}
	return b
}

// marshalBoth marshals t through the zeroing path (a zeroed buffer to reuse)
// and through the fresh-buffer path with dirty memory, and requires the same
// bytes, with Marshal's own (real allocator) result too.
func marshalBoth(t testing.TB, tr *Tree) {
	t.Helper()
	want, err := tr.AppendMarshal(make([]byte, 0, 1))
	if err != nil {
		return
	}
	saved := allocOut
	allocOut = dirtyAlloc
	got, err2 := tr.Marshal()
	allocOut = saved
	if err2 != nil || !bytes.Equal(got, want) {
		t.Fatalf("dirty fresh buffer differs from the zeroing path (%v)", err2)
	}
	if real, err := tr.Marshal(); err != nil || !bytes.Equal(real, want) {
		t.Fatalf("Marshal differs from the zeroing path (%v)", err)
	}
}

func TestMarshalWritesEveryByte(t *testing.T) {
	for _, p := range corpus(t) {
		tr, err := Parse(mustRead(t, p))
		if err != nil {
			continue
		}
		marshalBoth(t, tr)
	}
	marshalBoth(t, New())
	marshalBoth(t, sampleTree())
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 300; i++ {
		marshalBoth(t, randomTree(rng))
	}
}

// FuzzMarshalNoZero: any tree Parse accepts marshals to the same bytes through
// a buffer full of 0xAA as through a zeroed one.
func FuzzMarshalNoZero(f *testing.F) {
	for _, tr := range []*Tree{New(), sampleTree()} {
		b, _ := tr.Marshal()
		f.Add(b)
	}
	files, _ := filepath.Glob("testdata/dtc/*.dtb")
	for _, p := range files {
		if b, err := os.ReadFile(p); err == nil {
			f.Add(b)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		tr, err := Parse(data)
		if err != nil {
			return
		}
		marshalBoth(t, tr)
	})
}

// TestNoZeroBytes gates the strings.Builder + unsafe trick: if a Go release
// changes what it relies on, this fails and the path must be dropped.
func TestNoZeroBytes(t *testing.T) {
	for _, n := range []int{1, 7, 56, 4096, 1<<16 + 3, 3 << 20} {
		b := noZeroBytes(n)
		if len(b) != n || cap(b) != n {
			t.Fatalf("noZeroBytes(%d): len %d cap %d", n, len(b), cap(b))
		}
		for i := range b {
			b[i] = byte(i)
		}
		for i := range b {
			if b[i] != byte(i) {
				t.Fatalf("noZeroBytes(%d): byte %d not retained", n, i)
			}
		}
	}
}
