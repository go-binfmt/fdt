# go-binfmt/fdt

[![CI](https://github.com/go-binfmt/fdt/actions/workflows/ci.yml/badge.svg)](https://github.com/go-binfmt/fdt/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/go-binfmt/fdt.svg)](https://pkg.go.dev/github.com/go-binfmt/fdt)
[![License: BSD-3-Clause](https://img.shields.io/badge/license-BSD--3--Clause-0A6E96)](LICENSE)

A pure-Go reader and writer for **devicetree blobs** (DTB, format version 17):
the format of `dtc -O dtb` and of the FIT images U-Boot loads. No cgo, no
libfdt, no `dtc` on the build host.

```
go install github.com/go-binfmt/fdt/cmd/fdt@latest

fdt check board.dtb                    # parse, refuse if malformed
fdt dump  board.dtb                    # devicetree source on stdout
fdt ls    board.dtb /cpus              # subnodes
fdt get   board.dtb /cpus/cpu@0 reg    # a property (-t s|u32|u64|x picks the format)
```

```go
import "github.com/go-binfmt/fdt"

t, err := fdt.Parse(blob)            // every bound checked; errors wrap fdt.ErrFormat
cpu, _ := t.Find("/cpus/cpu@0")
reg, _ := cpu.Uint32s("reg")
cpu.SetString("status", "okay")
out, _ := t.Marshal()                // byte-identical to dtc for the same tree
```

The library is a tree: `Tree{BootCPUID, Reservations, Root}`, `Node{Name, Props,
Children}`, `Prop{Name, Value}`. `Find`/`Lookup`/`Child` resolve paths (a
component without `@` matches `name@unit-address`, as libfdt's
`fdt_subnode_offset` does), the typed getters (`Uint32`, `Uint64`, `Cell`,
`Uint32s`, `String`, `StringList`, `Bytes`) refuse a value of the wrong shape
(`ErrValue`), and the setters (`Set*`, `AddChild`, `Ensure`, `DeleteProp`,
`DeleteChild`) build or edit a tree for later FIT use.

## Reading

`Parse` takes untrusted bytes. Every header field, the reservation map, the
structure block and the strings block are checked against the input length
without overflowing, so the result is the same on 32-bit hosts; nesting deeper
than `MaxDepth` (128), duplicate node or property names, a property name
outside the strings block, misaligned offsets, overlapping blocks, a truncated
or unknown token, a second root and a property after a subnode are all refused. Version 17 and 16 blobs (`last_comp_version` 16) are read; anything
older is `ErrVersion`. Nothing is truncated or guessed.

## Writing

`Marshal` writes the layout `dtc` writes, including its string table (a name
that is the tail of one already present reuses it). The result is
**byte-identical** to `dtc -I dts -O dtb` for the same tree. CI proves it
against the real `dtc` on random trees and on every blob of dtc's own test
suite, and a tree that would not parse back is refused.

## Assurance

* **Differential**: writes against `dtc`, reads against `fdtget`, in CI with the
  tools required (`FDT_REQUIRE_DTC`), so a runner that loses them fails instead
  of skipping.
* **Fuzzed**: `FuzzParse`, with the dtc test suite compiled to blobs as the
  committed corpus (`testdata/fuzz/FuzzParse`); CI replays it and fuzzes 60 s per
  run. A local 60 s run did 37.7 million executions with no finding.
* **100 % statement coverage** of the library and the command, gated in CI, and a
  mutation sweep (`mutsweep`) of every refusal.
* **govulncheck** in CI (`vuln.yml`, daily as well).
* **Portable**: tests run on amd64, 32-bit (`386`), big-endian `s390x` under
  qemu, and macOS; the build matrix covers Linux (amd64, arm64, riscv64,
  ppc64le, s390x, loong64, 386), macOS, Windows and the BSDs.

## Performance

Single core, interleaved rounds, against libfdt (C, `-O2`): `fdt.Parse` against
`fdt_check_full` plus a visit of every node and property, `Marshal` against the
`fdt_create` ... `fdt_finish` replay of the same tree. `go run ./internal/bench
-dir <dir>` reproduces it; CI runs it pinned (`taskset -c 0`) and prints the
table in the job summary.

Measured by the CI `bench` job (linux/amd64 runner, `taskset -c 0`, 2026-11-29, load 0.49, median ns/op, ratio = libfdt / fdt, so above 1 means fdt is faster). Each owning call is shown against the libfdt mode that does the same work (`parse-own`: malloc + memcpy + check + visit; `write-fresh`: a new malloc buffer per call), and against libfdt in place or into a reused buffer:

| blob | operation | libfdt | fdt | libfdt / fdt |
|---|---|---:|---:|---:|
| board 40 nodes (7.3 KiB) | Parse vs libfdt on a private copy | 19.4 us | 9.0 us | 2.17x |
| board 40 nodes (7.3 KiB) | ParseShared vs libfdt in place | 18.9 us | 8.5 us | 2.24x |
| board 40 nodes (7.3 KiB) | Marshal vs libfdt into a fresh buffer | 25.7 us | 9.0 us | 2.85x |
| board 40 nodes (7.3 KiB) | AppendMarshal vs libfdt into a reused buffer | 25.4 us | 8.5 us | 2.99x |
| board 2000 nodes (349.9 KiB) | Parse vs libfdt on a private copy | 955.2 us | 546.1 us | 1.75x |
| board 2000 nodes (349.9 KiB) | ParseShared vs libfdt in place | 962.2 us | 503.8 us | 1.91x |
| board 2000 nodes (349.9 KiB) | Marshal vs libfdt into a fresh buffer | 1.25 ms | 383.6 us | 3.27x |
| board 2000 nodes (349.9 KiB) | AppendMarshal vs libfdt into a reused buffer | 1.25 ms | 344.1 us | 3.65x |
| board 100000 nodes (17.1 MiB) | Parse vs libfdt on a private copy | 49.42 ms | 22.69 ms | 2.18x |
| board 100000 nodes (17.1 MiB) | ParseShared vs libfdt in place | 48.36 ms | 34.67 ms | 1.40x |
| board 100000 nodes (17.1 MiB) | Marshal vs libfdt into a fresh buffer | 70.24 ms | 24.00 ms | 2.93x |
| board 100000 nodes (17.1 MiB) | AppendMarshal vs libfdt into a reused buffer | 59.31 ms | 24.01 ms | 2.47x |
| FIT-like, 3 x 8 MiB data (24.0 MiB) | Parse vs libfdt on a private copy | 530.2 us | 532.0 us | 1.00x |
| FIT-like, 3 x 8 MiB data (24.0 MiB) | ParseShared vs libfdt in place | 6.7 us | 2.8 us | 2.42x |
| FIT-like, 3 x 8 MiB data (24.0 MiB) | Marshal vs libfdt into a fresh buffer | 17.55 ms | 515.6 us | 34.04x |
| FIT-like, 3 x 8 MiB data (24.0 MiB) | AppendMarshal vs libfdt into a reused buffer | 1.78 ms | 481.3 us | 3.71x |

Each case is timed with only its own data live, as libfdt runs one case per
process. An earlier table of this section kept every case's tree live, which
made the garbage collector run rarely and flattered the node-heavy `Parse`
rows (1.49x to 1.79x); a collector-free reference against a small live heap
is the fair comparison. `Parse` of a node-heavy blob was below libfdt (0.93x
at 2000 nodes, 0.57x at 100000, issue #2) because it allocated and collected
many small objects; slab allocation (below) fixed it. On a 24 MiB payload it
ties libfdt's malloc plus memcpy (1.00x), the floor of one allocation and one
copy. For large payloads
use `ParseShared` and `AppendMarshal`.

**Memory model of `Parse`.** A first pass over the structure block counts the
nodes, properties and children it actually contains (bounded by the blob size),
then `Parse` allocates one `[]Node`, one `[]Prop` and one `[]*Node` and cuts
each node's `Props` and `Children` from them with capacity limited to the
node's own region: an `append` by a caller reallocates and never writes into a
neighbour. About 30 allocations per `Parse` at 2000 nodes, whatever the node
count (600567 before at 100000 nodes). The price is that the whole tree lives
as long as any one `*Node` or `Prop` slice taken from it does; copy what you
keep if you drop the tree. `Marshal` writes every byte of a fresh
buffer without zeroing it first; `TestMarshalWritesEveryByte` and
`FuzzMarshalNoZero` check that none of it is left to old memory.

## Licence

BSD-3-Clause. `testdata/dtc` and the matching fuzz seeds are compiled from the
dtc test suite (GPL-2.0-or-later) and are test data only; see
`testdata/NOTICE.md`.
