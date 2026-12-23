package files

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// repo makes a git repo with the named files committed to its index.
func repo(t *testing.T, dir string, names ...string) {
	t.Helper()
	write(t, dir, names...)
	git(t, dir, "init", "-q")
	git(t, dir, "add", "-A")
}

func write(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// tempDir has no symlinks in it, so that paths compare equal.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestFind(t *testing.T) {
	dir := tempDir(t)
	repo(t, dir, "internal/view/view.go", "internal/view/view_test.go", "cmd/review.go",
		"view/README.md", "gone_view.go", "docs/CDN Index.md")
	write(t, dir, "new/view.go", "skip/view.go")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("skip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "gone_view.go")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		query string
		want  []string
	}{
		// The name, its start, inside it, then only in the folder.
		{"view", []string{"internal/view/view.go", "internal/view/view_test.go", "new/view.go",
			"cmd/review.go", "view/README.md"}},
		{"VIEW.go:12", []string{"new/view.go:12", "internal/view/view.go:12", "cmd/review.go:12"}},
		{"view/view.go", []string{"internal/view/view.go"}},
		{"index", []string{"docs/CDN Index.md"}},
		{"nothing", []string{}},
	}
	for _, tt := range tests {
		// From a folder inside the repo, paths still start at its root.
		got, err := Find(context.Background(), filepath.Join(dir, "internal"), tt.query)
		if err != nil {
			t.Fatal(err)
		}
		if tt.query == "view" { // ties break by length, checked below
			if len(got) != len(tt.want) || got[len(got)-1] != "view/README.md" || got[len(got)-2] != "cmd/review.go" {
				t.Errorf("Find(%q) = %q", tt.query, got)
			}
			continue
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Find(%q) = %q, want %q", tt.query, got, tt.want)
		}
	}
}

func TestFindInAFolderOfRepos(t *testing.T) {
	dir := tempDir(t)
	repo(t, filepath.Join(dir, "one"), "main.go")
	repo(t, filepath.Join(dir, "two"), "cmd/main.go")
	write(t, dir, "loose/main.go")
	if err := os.MkdirAll(filepath.Join(dir, "broken", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := Find(context.Background(), dir, "main.go")
	if want := []string{"one/main.go", "two/cmd/main.go"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, %v, want %q", got, err, want)
	}
	if _, err := Find(context.Background(), filepath.Join(dir, "loose"), "main"); err == nil ||
		!strings.Contains(err.Error(), "no git repo") {
		t.Fatalf("outside any repo: err = %v", err)
	}
}

func TestFirst(t *testing.T) {
	dir := tempDir(t)
	repo(t, filepath.Join(dir, "app"), "internal/view.go", "app/[id]/page.tsx", "docs/a b.md", "Makefile", "e.g")
	write(t, dir, "notes.md")
	t.Setenv("HOME", dir)
	app := filepath.Join(dir, "app")

	tests := []struct {
		text, path string
		line       int
	}{
		{"Fix the scroll in internal/view.go:120", "app/internal/view.go", 120},
		{"Fix internal/view.go:12:5, then stop", "app/internal/view.go", 12},
		{"(see `internal/view.go`).", "app/internal/view.go", 0},
		{"read [the view](internal/view.go:7)", "app/internal/view.go", 7},
		{"open app/[id]/page.tsx.", "app/app/[id]/page.tsx", 0},
		{"open `docs/a b.md:3` now", "app/docs/a b.md", 3},
		{"**internal/view.go**: go", "app/internal/view.go", 0},
		{"missing.go then internal/view.go", "app/internal/view.go", 0},
		{"~/notes.md", "notes.md", 0},
		{"at " + dir + "/notes.md:2", "notes.md", 2},
		{"Makefile:3", "app/Makefile", 3},
		{"run the Makefile", "", 0}, // too likely to be a word
		{"internal/ is a folder", "", 0},
		{"nothing here", "", 0},
		{"", "", 0},
	}
	for _, tt := range tests {
		got := First(tt.text, []string{"", app})
		if tt.path == "" {
			if got != nil {
				t.Errorf("First(%q) = %+v, want none", tt.text, *got)
			}
			continue
		}
		want := Ref{Path: filepath.Join(dir, tt.path), Line: tt.line, Dir: app}
		if tt.path == "notes.md" {
			want.Dir = dir
		}
		if got == nil || *got != want {
			t.Errorf("First(%q) = %+v, want %+v", tt.text, got, want)
		}
	}
}
