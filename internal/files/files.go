// Package files finds the files that a plan names: by a part of a
// name while someone types, and by path in text already written.
package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

const (
	maxFound = 50 // more than anyone reads in a list
	maxGit   = 8  // git processes at a time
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

// Find lists the files in dir's repo whose path contains query, best
// match first, relative to the repo. In a folder of repos it searches
// each of them, relative to the folder. A :LINE at the end of query is
// not searched for, and comes back at the end of every path.
func Find(ctx context.Context, dir, query string) ([]string, error) {
	query, line := cutLine(query)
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

	q := strings.ToLower(query)
	type match struct {
		path string
		rank int
	}
	var found []match
	for _, l := range lists {
		for _, p := range l {
			if r := rank(strings.ToLower(p), q); r >= 0 {
				found = append(found, match{p, r})
			}
		}
	}
	// One broken repo in a folder of them hides nothing else.
	if len(found) == 0 {
		if err := errors.Join(errs...); err != nil {
			return nil, err
		}
	}
	sort.Slice(found, func(i, j int) bool {
		a, b := found[i], found[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if len(a.path) != len(b.path) {
			return len(a.path) < len(b.path)
		}
		return a.path < b.path
	})

	out := []string{}
	for _, m := range found {
		// git still lists a file that was deleted but not committed.
		if len(out) == maxFound || !isFile(filepath.Join(base, m.path)) {
			continue
		}
		if line > 0 {
			m.path += ":" + strconv.Itoa(line)
		}
		out = append(out, m.path)
	}
	return out, nil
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
		if p != "" {
			paths = append(paths, path.Join(repo, p))
		}
	}
	return paths, nil
}

// rank is lower for a better match, and -1 for none.
func rank(p, query string) int {
	base := path.Base(p)
	switch {
	case base == query, p == query, strings.HasSuffix(p, "/"+query):
		return 0
	case strings.HasPrefix(base, query):
		return 1
	case strings.Contains(base, query):
		return 2
	case strings.Contains(p, query):
		return 3
	}
	return -1
}

// Ref is a file that text names.
type Ref struct {
	Path string `json:"path"` // absolute
	Line int    `json:"line,omitempty"`
	Dir  string `json:"dir"` // its repo, or its folder outside one
}

// First returns the first file that text names, or nil. A relative
// path is tried under each base in turn. Only files that exist count,
// so a word with a dot or a slash in it is not mistaken for one.
func First(text string, bases []string) *Ref {
	for _, c := range candidates(text) {
		p, line := cutLine(c)
		if !strings.ContainsAny(p, "./") && line == 0 {
			continue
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
			dir := Root(filepath.Dir(t))
			if dir == "" {
				dir = filepath.Dir(t)
			}
			return &Ref{Path: t, Line: line, Dir: dir}
		}
	}
	return nil
}

// candidates are the parts of text that could be a path, in order.
func candidates(text string) []string {
	var out []string
	for i, part := range strings.Split(text, "`") {
		// Between backticks, a path can have spaces.
		if i%2 == 1 {
			out = append(out, part)
		}
		for _, word := range strings.FieldsFunc(part, unicode.IsSpace) {
			// Whole first: app/[id]/page.tsx is one path. Then in
			// pieces, for [a link](docs/a.md).
			out = append(out, strings.Trim(word, "\"'(<>),.;:!?"))
			for _, piece := range strings.FieldsFunc(word, func(r rune) bool {
				return strings.ContainsRune("()[]<>\"',;|*", r)
			}) {
				out = append(out, strings.TrimRight(piece, ".:!?"))
			}
		}
	}
	return out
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
