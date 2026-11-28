package fdt

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"testing"
)

// slabBlob: a root with kids children, each with props properties.
func slabBlob(kids, props int) []byte {
	st := tBegin("")
	strs := []byte("p\x00")
	for i := 0; i < kids; i++ {
		st = append(st, tBegin(fmt.Sprintf("n%d", i))...)
		for j := 0; j < props; j++ {
			// Distinct names are not needed in the strings block: one name
			// per node is enough, so use one property per name offset 0.
			if j > 0 {
				break
			}
			st = append(st, tProp(0, []byte{1, 2, 3, 4})...)
		}
		st = append(st, tEnd()...)
	}
	st = append(st, tEnd()...)
	st = append(st, tFinish()...)
	return rawBlob(nil, st, strs)
}

// Parse allocates a constant number of times, whatever the node count.
func TestParseAllocationsDoNotGrowWithNodes(t *testing.T) {
	small, big := slabBlob(10, 1), slabBlob(5000, 1)
	a := testing.AllocsPerRun(5, func() { Parse(small) })
	b := testing.AllocsPerRun(5, func() { Parse(big) })
	if b > 64 { // the counts grow by doubling and a wide node has a dedup map, no more
		t.Fatalf("allocs/op grew with the tree: %v for 10 nodes, %v for 5000", a, b)
	}
}

// Appending to a node's Props or Children must reallocate, never write into
// the slab region of a neighbour.
func TestSlabAppendCannotReachASibling(t *testing.T) {
	tr, err := Parse(slabBlob(3, 1))
	if err != nil {
		t.Fatal(err)
	}
	k := tr.Root.Children
	if len(k) != 3 {
		t.Fatalf("%d children", len(k))
	}
	for _, n := range k {
		if len(n.Props) != cap(n.Props) {
			t.Fatalf("Props len %d cap %d: the region is not capacity-limited", len(n.Props), cap(n.Props))
		}
	}
	before := k[1].Props[0].Name
	k[0].Props = append(k[0].Props, Prop{Name: "x", Value: []byte{9}})
	if k[1].Props[0].Name != before || len(k[1].Props) != 1 {
		t.Fatal("append to one node's Props changed its sibling")
	}
	kids := tr.Root.Children
	extra := &Node{Name: "extra"}
	k[0].Children = append(k[0].Children, extra)
	k[1].Children = append(k[1].Children, extra)
	tr.Root.Children = append(tr.Root.Children, extra)
	for i := range kids {
		if kids[i] != k[i] {
			t.Fatal("append moved a child pointer")
		}
	}
	if len(k[2].Children) != 0 {
		t.Fatal("append to one node's Children reached a sibling")
	}
	// Children of the root keep their own region too.
	tr2, _ := Parse(slabBlob(3, 1))
	r := tr2.Root
	if len(r.Children) != cap(r.Children) {
		t.Fatalf("root Children len %d cap %d", len(r.Children), cap(r.Children))
	}
}

// A hostile blob made only of tiny nodes (refused for duplicate names) costs a
// bounded multiple of its own size, under a memory limit.
func TestSlabBombIsBounded(t *testing.T) {
	old := debug.SetMemoryLimit(512 << 20)
	defer debug.SetMemoryLimit(old)
	const n = 200000
	st := tBegin("")
	for i := 0; i < n; i++ {
		st = append(st, tBegin("a")...)
		st = append(st, tEnd()...)
	}
	st = append(st, tEnd()...)
	st = append(st, tFinish()...)
	blob := rawBlob(nil, st, nil)
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	if _, err := Parse(blob); err == nil {
		t.Fatal("duplicate node names accepted")
	}
	runtime.ReadMemStats(&m1)
	got := m1.TotalAlloc - m0.TotalAlloc
	if limit := uint64(16 * len(blob)); got > limit {
		t.Fatalf("parsing %d bytes allocated %d, over %d", len(blob), got, limit)
	}
}

// The counting pass stops where walk fails: truncations and malformed tokens
// are refused, never an out-of-range slab index.
func TestSlabCountingStopsWhereWalkFails(t *testing.T) {
	good := cat(tBegin(""), tProp(0, []byte{1}), tBegin("a"), tEnd(), tEnd(), tFinish())
	for cut := 0; cut < len(good); cut++ {
		Parse(rawBlob(nil, good[:cut], []byte("p\x00")))
	}
	bad := [][]byte{
		cat(tBegin(""), tEnd(), tEnd(), tFinish()),                 // END_NODE without a node
		cat(tProp(0, nil), tFinish()),                              // property outside a node
		cat(u32(tokBeginNode), []byte("abc")),                      // unterminated name
		cat(tBegin(""), u32(tokProp, 1<<31, 0), tEnd(), tFinish()), // huge property
		cat(tBegin(""), u32(tokProp, 4)),                           // truncated property
		cat(tBegin(""), tEnd(), tBegin("x"), tEnd(), tFinish()),    // second root
		cat(tBegin(""), u32(0x7777), tEnd(), tFinish()),            // unknown token
	}
	for i, st := range bad {
		if _, err := Parse(rawBlob(nil, st, []byte("p\x00"))); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
	deep := tBegin("")
	for i := 0; i < MaxDepth+2; i++ {
		deep = append(deep, tBegin("d")...)
	}
	if _, err := Parse(rawBlob(nil, deep, nil)); err == nil {
		t.Error("over-deep nesting accepted")
	}
}

// fanTree: nodes with at most 6 children (no dedup map), depth levels deep.
func fanTree(name string, depth int) []byte {
	st := cat(tBegin(name), tProp(0, []byte{1, 2, 3, 4}))
	if depth > 0 {
		for i := 0; i < 6; i++ {
			st = append(st, fanTree(fmt.Sprintf("n%d", i), depth-1)...)
		}
	}
	return append(st, tEnd()...)
}

func TestParseAllocationsConstantOnABalancedTree(t *testing.T) {
	mk := func(d int) []byte {
		return rawBlob(nil, cat(fanTree("", d), tFinish()), []byte("p\x00"))
	}
	small, big := mk(2), mk(5)
	a := testing.AllocsPerRun(5, func() { Parse(small) })
	b := testing.AllocsPerRun(5, func() { Parse(big) })
	if b > 32 {
		t.Fatalf("allocs/op grew with the tree: %v for 43 nodes, %v for 9331", a, b)
	}
}
