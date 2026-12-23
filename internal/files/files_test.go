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

func TestList(t *testing.T) {
	dir := tempDir(t)
	repo(t, dir, "internal/view.go", "gone.go", "docs/a b.md", "z.go")
	write(t, dir, "new.go", "skip/x.go")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("skip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "gone.go")); err != nil {
		t.Fatal(err)
	}
	// From a folder inside the repo, paths still start at its root.
	got, err := List(context.Background(), filepath.Join(dir, "internal"))
	want := []string{"z.go", "new.go", ".gitignore", "docs/a b.md", "internal/view.go"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, %v, want %q", got, err, want)
	}
}

func TestListInAFolderOfRepos(t *testing.T) {
	dir := tempDir(t)
	repo(t, filepath.Join(dir, "one"), "main.go")
	repo(t, filepath.Join(dir, "two"), "cmd/main.go")
	write(t, dir, "loose/main.go")
	if err := os.MkdirAll(filepath.Join(dir, "broken", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := List(context.Background(), dir)
	if want := []string{"one/main.go", "two/cmd/main.go"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, %v, want %q", got, err, want)
	}
	if _, err := List(context.Background(), filepath.Join(dir, "loose")); err == nil ||
		!strings.Contains(err.Error(), "no git repo") {
		t.Fatalf("outside any repo: err = %v", err)
	}
}

func TestScan(t *testing.T) {
	dir := tempDir(t)
	repo(t, filepath.Join(dir, "app"), "internal/view.go", "app/[id]/page.tsx", "docs/a b.md", "Makefile", "x.go")
	write(t, dir, "notes.md")
	t.Setenv("HOME", dir)
	app := filepath.Join(dir, "app")

	type hit struct {
		text, path string
		line       int
	}
	tests := []struct {
		text  string
		whole bool
		want  []hit
	}{
		{"Fix the scroll in internal/view.go:120", false, []hit{{"internal/view.go:120", "app/internal/view.go", 120}}},
		{"Fix (internal/view.go:12:5), then x.go.", false, []hit{
			{"internal/view.go:12:5", "app/internal/view.go", 12}, {"x.go", "app/x.go", 0}}},
		{"./x.go,internal/view.go", false, []hit{{"./x.go", "app/x.go", 0}, {"internal/view.go", "app/internal/view.go", 0}}},
		{"open app/[id]/page.tsx.", false, []hit{{"app/[id]/page.tsx", "app/app/[id]/page.tsx", 0}}},
		{"docs/a b.md:3", true, []hit{{"docs/a b.md:3", "app/docs/a b.md", 3}}},
		{"docs/a b.md:3", false, nil},
		{"go run x.go", true, []hit{{"x.go", "app/x.go", 0}}},
		{"é 猫 x.go 猫", false, []hit{{"x.go", "app/x.go", 0}}},
		{"~/notes.md and " + dir + "/notes.md:2", false, []hit{
			{"~/notes.md", "notes.md", 0}, {dir + "/notes.md:2", "notes.md", 2}}},
		{"Makefile:3 but not the Makefile", false, []hit{{"Makefile:3", "app/Makefile", 3}}},
		{"gone.go, internal/, e.g. this", false, nil},
		{"", true, nil},
	}
	for _, tt := range tests {
		var got []hit
		for _, f := range Scan(tt.text, tt.whole, []string{"", app}) {
			rel, err := filepath.Rel(dir, f.Ref.Path)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, hit{tt.text[f.Start:f.End], rel, f.Ref.Line})
			if want := map[bool]string{true: dir, false: app}[rel == "notes.md"]; f.Ref.Dir != want {
				t.Errorf("Scan(%q): dir %q, want %q", tt.text, f.Ref.Dir, want)
			}
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Scan(%q) = %+v, want %+v", tt.text, got, tt.want)
		}
	}
}
