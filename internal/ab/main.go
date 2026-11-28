// Command ab runs the same benchmarks against two tags of this repository,
// each built from a clean clone, and alternates the two binaries round by
// round on the same machine, so a slow runner or a noisy neighbour hits both.
// It prints the median ns/op and the allocs/op of each tag.
//
//	taskset -c 0 go run ./internal/ab -repo . -a v0.1.0 -b v0.1.1 -rounds 15
package main

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

//go:embed abbench.txt
var benchSource []byte

var osExit = os.Exit

func main() {
	if err := RootCmd().Execute(); err != nil {
		osExit(2)
	}
}

// RootCmd builds the command.
func RootCmd() *cobra.Command {
	var repo, a, b, bench, benchtime, dir string
	var rounds int
	cmd := &cobra.Command{
		Use:           "ab",
		Short:         "interleave the same benchmarks over two tags",
		SilenceUsage:  true,
		SilenceErrors: false,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd.OutOrStdout(), repo, a, b, bench, benchtime, dir, rounds)
		},
	}
	f := cmd.Flags()
	f.StringVar(&repo, "repo", ".", "repository (path or URL) to clone the tags from")
	f.StringVarP(&a, "a", "a", "", "first tag (required)")
	f.StringVarP(&b, "b", "b", "", "second tag (required)")
	f.StringVar(&bench, "bench", "ABAppendReuse|ABMarshalFresh|ABParse", "benchmark regexp")
	f.StringVar(&benchtime, "benchtime", "1s", "per-benchmark time of one round")
	f.StringVar(&dir, "dir", "", "directory for the clones (default: a new temporary one)")
	f.IntVar(&rounds, "rounds", 11, "alternating rounds")
	_ = cmd.MarkFlagRequired("a")
	_ = cmd.MarkFlagRequired("b")
	return cmd
}

type result struct {
	ns     map[string][]float64
	allocs map[string]float64
}

func run(out io.Writer, repo, a, b, bench, benchtime, dir string, rounds int) error {
	if rounds < 1 {
		return fmt.Errorf("rounds must be at least 1")
	}
	if dir == "" {
		d, err := os.MkdirTemp("", "fdt-ab-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(d)
		dir = d
	}
	tags := []string{a, b}
	bins := make([]string, 2)
	for i, tag := range tags {
		src := filepath.Join(dir, strconv.Itoa(i)+"-"+tag)
		if err := sh("", "git", "clone", "--quiet", "--depth", "1", "--branch", tag, repo, src); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(src, "ab_bench_test.go"), benchSource, 0o644); err != nil {
			return err
		}
		bins[i] = filepath.Join(dir, strconv.Itoa(i)+"-"+tag+".test")
		if err := sh(src, "go", "test", "-c", "-o", bins[i], "."); err != nil {
			return err
		}
	}
	res := [2]*result{{map[string][]float64{}, map[string]float64{}}, {map[string][]float64{}, map[string]float64{}}}
	for r := 0; r < rounds; r++ {
		order := []int{0, 1}
		if r%2 == 1 {
			order = []int{1, 0}
		}
		for _, i := range order {
			o, err := exec.Command(bins[i], "-test.run=^$", "-test.bench="+bench, "-test.benchtime="+benchtime, "-test.cpu=1").CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s: %v\n%s", tags[i], err, o)
			}
			for _, s := range parseBench(string(o)) {
				res[i].ns[s.name] = append(res[i].ns[s.name], s.ns)
				res[i].allocs[s.name] = s.allocs
			}
		}
	}
	fmt.Fprintf(out, "%d alternating rounds, median ns/op (first tag runs first on even rounds)\n\n", rounds)
	fmt.Fprintf(out, "| benchmark | %s ns/op | %s ns/op | %s / %s | %s allocs | %s allocs |\n|---|---:|---:|---:|---:|---:|\n", a, b, a, b, a, b)
	names := make([]string, 0, len(res[0].ns))
	for n := range res[0].ns {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		ma, mb := median(res[0].ns[n]), median(res[1].ns[n])
		fmt.Fprintf(out, "| %s | %.0f | %.0f | %.2fx | %.0f | %.0f |\n", n, ma, mb, ma/mb, res[0].allocs[n], res[1].allocs[n])
	}
	return nil
}

type sample struct {
	name   string
	ns     float64
	allocs float64
}

var benchLine = regexp.MustCompile(`^(Benchmark\S+?)(?:-\d+)?\s+\d+\s+([0-9.]+) ns/op(?:.*?\s([0-9.]+) allocs/op)?`)

// parseBench reads the result lines of `go test -bench` output.
func parseBench(s string) []sample {
	var r []sample
	for _, l := range strings.Split(s, "\n") {
		m := benchLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		ns, _ := strconv.ParseFloat(m[2], 64)
		al, _ := strconv.ParseFloat(m[3], 64)
		r = append(r, sample{m[1], ns, al})
	}
	return r
}

func median(v []float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	var m float64
	if len(s) > 0 {
		m = s[len(s)/2]
	}
	return m
}

func sh(dir, name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Dir = dir
	if o, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("%s %s: %v\n%s", name, strings.Join(args, " "), err, o)
	}
	return nil
}
