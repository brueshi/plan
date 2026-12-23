package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/brueshi/plan/internal/files"
	"github.com/brueshi/plan/internal/tasklist"
)

// span is a run of text to draw. One that names a file links to it.
type span struct {
	tasklist.Span
	File *files.Ref `json:"file,omitempty"`

	isPath bool // Text is the path itself, not a link's label
}

// linker finds the files that a plan's text names.
type linker struct {
	bases []string
	named map[string][]string // the paths under each file name
}

// spans splits text where it names a file.
func (l linker) spans(in []tasklist.Span) []span {
	out := []span{}
	for _, sp := range in {
		if sp.Target != "" {
			out = append(out, span{Span: sp, File: files.Resolve(sp.Target, l.bases)})
			continue
		}
		if sp.Link != "" {
			out = append(out, span{Span: sp})
			continue
		}
		at := 0
		cut := func(end int) {
			if part := sp; end > at {
				part.Text = sp.Text[at:end]
				out = append(out, span{Span: part})
			}
		}
		for _, f := range files.Scan(sp.Text, sp.Code, l.bases) {
			cut(f.Start)
			at = f.End
			out = append(out, span{Span: sp, File: f.Ref, isPath: true})
			name := filepath.Base(f.Ref.Path)
			if !slices.Contains(l.named[name], f.Ref.Path) {
				l.named[name] = append(l.named[name], f.Ref.Path)
			}
		}
		cut(len(sp.Text))
	}
	return out
}

func (l linker) lines(text string) [][]span {
	var out [][]span
	for _, line := range tasklist.Lines(text) {
		out = append(out, l.spans(line))
	}
	return out
}

// shorten draws each path as its file name, with as many folders as it
// takes to tell it from the plan's other files of that name.
func (l linker) shorten(lines [][]span) {
	for _, line := range lines {
		for i, sp := range line {
			if !sp.isPath {
				continue
			}
			name := shortName(sp.File.Path, l.named[filepath.Base(sp.File.Path)])
			if sp.File.Line > 0 {
				name += ":" + strconv.Itoa(sp.File.Line)
			}
			line[i].Text = name
		}
	}
}

func shortName(path string, all []string) string {
	parts := strings.Split(filepath.ToSlash(path), "/")
	for n := 1; n < len(parts); n++ {
		name := strings.Join(parts[len(parts)-n:], "/")
		if !slices.ContainsFunc(all, func(other string) bool {
			return other != path && strings.HasSuffix(filepath.ToSlash(other), "/"+name)
		}) {
			return name
		}
	}
	return path
}

func firstFile(lines [][]span) *files.Ref {
	for _, line := range lines {
		for _, sp := range line {
			if sp.File != nil {
				return sp.File
			}
		}
	}
	return nil
}
