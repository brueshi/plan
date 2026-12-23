// Package files lists the files that a plan can name, and finds the
// ones that its text does.
package files

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

const (
	maxFiles = 50000
	maxGit   = 8 // git processes at a time
)

// Root returns the repo that holds dir, or "" outside one. It runs no
// command, because the Rex block asks once a second.
func Root(dir string) string {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for {
		// A worktree has a .git file, not a directory.
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// List returns the files in dir's repo, relative to the repo, shortest
// path first. In a folder of repos it lists each of them, relative to the
// folder. It leaves out files that git ignores.
func List(ctx context.Context, dir string) ([]string, error) {
	base, repos, err := reposFor(dir)
	if err != nil {
		return nil, err
	}
	lists := make([][]string, len(repos))
	errs := make([]error, len(repos))
	slots := make(chan struct{}, maxGit)
	var wg sync.WaitGroup
	for i, repo := range repos {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			lists[i], errs[i] = list(ctx, base, repo)
		})
	}
	wg.Wait()

	all := slices.Concat(lists...)
	// One broken repo in a folder of them hides nothing else.
	if len(all) == 0 {
		return []string{}, errors.Join(errs...)
	}
	slices.SortFunc(all, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	})
	return all[:min(len(all), maxFiles)], nil
}

// reposFor returns the repos to search, as paths under base.
func reposFor(dir string) (base string, repos []string, err error) {
	if root := Root(dir); root != "" {
		return root, []string{"."}, nil
	}
	if base, err = filepath.Abs(dir); err != nil {
		return "", nil, err
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return "", nil, err
	}
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(base, e.Name(), ".git")); err == nil {
			repos = append(repos, e.Name())
		}
	}
	if len(repos) == 0 {
		return "", nil, fmt.Errorf("no git repo in %s to find files in", base)
	}
	return base, repos, nil
}

// list returns a repo's files, with new ones that git doesn't ignore.
func list(ctx context.Context, base, repo string) ([]string, error) {
	// A repo's own config can name a program for git to run here.
	cmd := exec.CommandContext(ctx, "git", "-c", "core.fsmonitor=false",
		"ls-files", "-z", "--cached", "--others", "--exclude-standard")
	cmd.Dir = filepath.Join(base, repo)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files in %s: %w: %s", repo, err, bytes.TrimSpace(stderr.Bytes()))
	}
	var paths []string
	for p := range strings.SplitSeq(string(out), "\x00") {
		// git still lists a file that was deleted but not committed.
		if p != "" && isFile(filepath.Join(base, repo, p)) {
			paths = append(paths, path.Join(repo, p))
		}
	}
	return paths, nil
}

// Ref is a file that text names.
type Ref struct {
	Path string `json:"path"` // absolute
	Line int    `json:"line,omitempty"`
	Dir  string `json:"dir"` // its repo, or its folder outside one
}

// Found is a file named in text, and where in the text.
type Found struct {
	Ref        *Ref
	Start, End int
}

// Scan finds the files that text names, in order. A relative path is
// tried under each base in turn. Only files that exist count, so a word
// with a dot or a slash in it is not mistaken for one. With whole, text
// can also be one path with spaces in it.
func Scan(text string, whole bool, bases []string) []Found {
	if whole {
		if ref := Resolve(text, bases); ref != nil {
			return []Found{{ref, 0, len(text)}}
		}
	}
	var out []Found
	find := func(start, end int) bool {
		ref := Resolve(text[start:end], bases)
		if ref != nil {
			out = append(out, Found{ref, start, end})
		}
		return ref != nil
	}
	eachField(text, 0, unicode.IsSpace, func(start, end int) {
		// Whole first: app/[id]/page.tsx is one path. Then in pieces,
		// for [view.go] or a.go,b.go.
		if find(trim(text, start, end)) {
			return
		}
		eachField(text[start:end], start, func(r rune) bool {
			return strings.ContainsRune("()[]<>\"',;|*`", r)
		}, func(start, end int) {
			find(trim(text, start, end))
		})
	})
	return out
}

// eachField calls fn with the bounds of each run of text without a
// separator, moved by offset.
func eachField(text string, offset int, sep func(rune) bool, fn func(start, end int)) {
	start := -1
	for i, r := range text {
		switch {
		case !sep(r) && start < 0:
			start = i
		case sep(r) && start >= 0:
			fn(offset+start, offset+i)
			start = -1
		}
	}
	if start >= 0 {
		fn(offset+start, offset+len(text))
	}
}

// trim leaves out the punctuation of the sentence around a path.
func trim(text string, start, end int) (int, int) {
	word := strings.TrimRight(text[start:end], "\"')>,.;:!?")
	end = start + len(word)
	return end - len(strings.TrimLeft(word, "\"'(<")), end
}

// Resolve returns the file that p, with or without a line, names, or nil.
func Resolve(p string, bases []string) *Ref {
	p, line := cutLine(p)
	// A bare word such as LICENSE is too likely to be only a word.
	if !strings.ContainsAny(p, "./") && line == 0 {
		return nil
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, rest)
		}
	}
	tries := []string{p}
	if !filepath.IsAbs(p) {
		tries = tries[:0]
		for _, b := range bases {
			if b != "" {
				tries = append(tries, filepath.Join(b, p))
			}
		}
	}
	for _, t := range tries {
		if !isFile(t) {
			continue
		}
		t = filepath.Clean(t)
		dir := Root(filepath.Dir(t))
		if dir == "" {
			dir = filepath.Dir(t)
		}
		return &Ref{Path: t, Line: line, Dir: dir}
	}
	return nil
}

var lineRe = regexp.MustCompile(`^(.+?):([0-9]{1,9})(?:[:-][0-9]+)?$`)

// cutLine splits view.go:120 into its path and line. The line is 0
// when there is none. A column or the end of a range is dropped.
func cutLine(s string) (string, int) {
	m := lineRe.FindStringSubmatch(s)
	if m == nil {
		return s, 0
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return s, 0
	}
	return m[1], n
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}
