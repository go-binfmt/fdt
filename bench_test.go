package fdt_test

import (
	"slices"
	"testing"

	"github.com/go-binfmt/fdt"
)

// fitTree is a FIT-like tree: three images of n bytes each.
func fitTree(n int) *fdt.Tree {
	t := fdt.New()
	img, _ := t.Root.AddChild("images")
	for _, name := range []string{"image-0", "image-1", "image-2"} {
		k, _ := img.AddChild(name)
		k.SetString("type", "kernel")
		k.Set("data", make([]byte, n))
	}
	return t
}

// The floor for any owning call on a FIT-like blob is one allocation of the
// blob's size plus one copy of it: BenchmarkAllocCopy measures exactly that.
func BenchmarkAllocCopy(b *testing.B) {
	blob, _ := fitTree(8 << 20).Marshal()
	b.SetBytes(int64(len(blob)))
	b.ReportAllocs()
	for b.Loop() {
		_ = slices.Clone(blob)
	}
}

// BenchmarkCopyOnly is the same copy into a buffer that is already allocated
// and faulted in: the difference with BenchmarkAllocCopy is the cost of a
// fresh 24 MiB allocation (page faults and GC), which no code in the package
// can remove.
func BenchmarkCopyOnly(b *testing.B) {
	blob, _ := fitTree(8 << 20).Marshal()
	dst := make([]byte, len(blob))
	b.SetBytes(int64(len(blob)))
	b.ReportAllocs()
	for b.Loop() {
		copy(dst, blob)
	}
}

func BenchmarkParseFIT(b *testing.B) {
	blob, _ := fitTree(8 << 20).Marshal()
	b.SetBytes(int64(len(blob)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := fdt.Parse(blob); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseSharedFIT(b *testing.B) {
	blob, _ := fitTree(8 << 20).Marshal()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := fdt.ParseShared(blob); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMarshalFIT(b *testing.B) {
	t := fitTree(8 << 20)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := t.Marshal(); err != nil {
			b.Fatal(err)
		}
	}
}
