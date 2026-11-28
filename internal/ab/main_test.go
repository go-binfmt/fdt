package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
}

func TestMedian(t *testing.T) {
	if m := median(nil); m != 0 {
		t.Fatalf("median(nil) = %v", m)
	}
	if m := median([]float64{3, 1, 2}); m != 2 {
		t.Fatalf("median = %v", m)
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

const tinyLib = `package fdt

import "errors"

type Node struct{}

func (n *Node) AddChild(string) (*Node, error) { return &Node{}, nil }
func (n *Node) SetString(string, string)       {}
func (n *Node) Set(string, []byte)             {}

type Tree struct{ Root *Node }

var errBoom = errors.New("boom")

func New() *Tree                                       { return &Tree{Root: &Node{}} }
func (t *Tree) AppendMarshal(b []byte) ([]byte, error) { return append(b, 1), nil }
func (t *Tree) Marshal() ([]byte, error)               { return []byte{1}, nil }
func Parse(b []byte) (*Tree, error)                    { return New(), nil }
`

// repoWith builds a one-commit repository tagged v1 holding a tiny fdt module
// and the extra files given (a name ending in / is a directory with a file).
func repoWith(t *testing.T, lib string, extra map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	files := map[string]string{"go.mod": "module github.com/go-binfmt/fdt\n\ngo 1.24\n", "fdt.go": lib}
	for k, v := range extra {
		files[k] = v
	}
	for name, body := range files {
		p := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "x")
	git(t, repo, "tag", "v1")
	return repo
}

func exec2(args ...string) (string, error) {
	var out bytes.Buffer
	cmd := RootCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func wantErr(t *testing.T, err error, sub string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), sub) {
		t.Fatalf("error = %v, want one containing %q", err, sub)
	}
}

func TestRunOnTinyRepo(t *testing.T) {
	repo := repoWith(t, tinyLib, nil)
	out, err := exec2("--repo", repo, "-a", "v1", "-b", "v1", "--rounds", "2", "--benchtime", "10x")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"BenchmarkABAppendReuse", "BenchmarkABMarshalFresh", "BenchmarkABParse"} {
		if !strings.Contains(out, n) {
			t.Errorf("no row for %s in\n%s", n, out)
		}
	}
}

func TestRoundsRefused(t *testing.T) {
	_, err := exec2("-a", "x", "-b", "y", "--rounds", "0")
	wantErr(t, err, "rounds must be at least 1")
}

func TestNoTempDir(t *testing.T) {
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "absent"))
	_, err := exec2("--repo", ".", "-a", "x", "-b", "y")
	wantErr(t, err, "no such file")
}

func TestUnknownTag(t *testing.T) {
	repo := repoWith(t, tinyLib, nil)
	_, err := exec2("--repo", repo, "-a", "nope", "-b", "v1", "--dir", t.TempDir())
	wantErr(t, err, "git clone")
}

func TestBenchFileNotWritable(t *testing.T) {
	// the tag already holds a directory where the benchmark file must go
	repo := repoWith(t, tinyLib, map[string]string{"ab_bench_test.go/keep": "x"})
	_, err := exec2("--repo", repo, "-a", "v1", "-b", "v1", "--dir", t.TempDir())
	wantErr(t, err, "is a directory")
}

func TestBuildFails(t *testing.T) {
	repo := repoWith(t, "package fdt\n", nil)
	_, err := exec2("--repo", repo, "-a", "v1", "-b", "v1", "--dir", t.TempDir())
	wantErr(t, err, "go test -c")
}

func TestBenchmarkFails(t *testing.T) {
	lib := strings.Replace(tinyLib, "return []byte{1}, nil", "return nil, errBoom", 1)
	repo := repoWith(t, lib, nil)
	_, err := exec2("--repo", repo, "-a", "v1", "-b", "v1", "--rounds", "1", "--benchtime", "1x", "--dir", t.TempDir())
	wantErr(t, err, "v1:")
}
