package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParseBench(t *testing.T) {
	out := "goos: linux\nBenchmarkABParse-1   \t     100\t   4490000 ns/op\t25165952 B/op\t      18 allocs/op\nBenchmarkOther  5  12.5 ns/op\nPASS\n"
	got := parseBench(out)
	if len(got) != 2 || got[0].name != "BenchmarkABParse" || got[0].ns != 4490000 || got[0].allocs != 18 {
		t.Fatalf("parseBench = %+v", got)
	}
	if got[1].name != "BenchmarkOther" || got[1].ns != 12.5 || got[1].allocs != 0 {
		t.Fatalf("second line = %+v", got[1])
	}
	if median(nil) != 0 || median([]float64{3, 1, 2}) != 2 {
		t.Fatal("median")
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if o, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, o)
	}
}

// A tiny module with one tag run twice: the driver clones, builds, alternates
// and prints one row per benchmark.
func TestRunOnTinyRepo(t *testing.T) {
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module github.com/go-binfmt/fdt\n\ngo 1.24\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "fdt.go"), []byte(`package fdt

type Node struct{}

func (n *Node) AddChild(string) (*Node, error) { return &Node{}, nil }
func (n *Node) SetString(string, string)       {}
func (n *Node) Set(string, []byte)             {}

type Tree struct{ Root *Node }

func New() *Tree                                       { return &Tree{Root: &Node{}} }
func (t *Tree) AppendMarshal(b []byte) ([]byte, error) { return append(b, 1), nil }
func (t *Tree) Marshal() ([]byte, error)               { return []byte{1}, nil }
func Parse(b []byte) (*Tree, error)                    { return New(), nil }
`), 0o644)
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "x")
	git(t, repo, "tag", "v1")
	var out bytes.Buffer
	cmd := RootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--repo", repo, "-a", "v1", "-b", "v1", "--rounds", "2", "--benchtime", "10x"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"BenchmarkABAppendReuse", "BenchmarkABMarshalFresh", "BenchmarkABParse"} {
		if !bytes.Contains(out.Bytes(), []byte(n)) {
			t.Errorf("no row for %s in\n%s", n, out.String())
		}
	}
}

func TestRoundsRefused(t *testing.T) {
	cmd := RootCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"-a", "x", "-b", "y", "--rounds", "0"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("rounds 0 accepted")
	}
}
