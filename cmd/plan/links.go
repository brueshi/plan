package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/brueshi/plan/internal/active"
	"github.com/brueshi/plan/internal/files"
	"github.com/brueshi/plan/internal/issues"
	"github.com/brueshi/plan/internal/tasklist"
)

// span is a run of text to draw. One that names a file or an issue
// links to it.
type span struct {
	tasklist.Span
	File  *files.Ref    `json:"file,omitempty"`
	Issue *issues.Issue `json:"issue,omitempty"`

	// Status is set on the text that is added after an issue's ID to
	// say how it stands. It is the kind of status, for a color.
	Status string `json:"status,omitempty"`

	isPath bool // Text is the path itself, not a link's label
}

// linker finds the files and the issues that a plan's text names.
type linker struct {
	bases  []string
	named  map[string][]string // the paths under each file name
	issues *issues.Set
}

func newLinker(planPath string) (linker, error) {
	bases, err := fileBases(planPath)
	if err != nil {
		return linker{}, err
	}
	set, err := loadIssues()
	if err != nil {
		// The plan matters more than its links to issues.
		// plan files, behind the @ list, reports this.
		set = &issues.Set{}
	}
	return linker{bases: bases, named: map[string][]string{}, issues: set}, nil
}

func loadIssues() (*issues.Set, error) {
	dir, err := active.StateDir()
	if err != nil {
		return nil, err
	}
	return issues.Load(filepath.Join(dir, issues.File))
}

// spans splits text where it names a file or an issue.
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
				out = append(out, l.issueSpans(part)...)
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

// issueSpans splits text where it names an issue, and
// adds the issue's status after its ID.
func (l linker) issueSpans(sp tasklist.Span) []span {
	var out []span
	at := 0
	add := func(end int, issue *issues.Issue) {
		if part := sp; end > at {
			part.Text = sp.Text[at:end]
			out = append(out, span{Span: part, Issue: issue})
		}
		at = end
	}
	for _, f := range l.issues.Scan(sp.Text) {
		add(f.Start, nil)
		add(f.End, f.Issue)
		if f.Issue.Status != "" {
			out = append(out, span{
				Span:   tasklist.Span{Text: " (" + f.Issue.Status + ")"},
				Status: f.Issue.Type,
			})
		}
	}
	add(len(sp.Text), nil)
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

// firstLinks returns the first file and the first issue in lines.
func firstLinks(lines [][]span) (file *files.Ref, issue *issues.Issue) {
	for _, line := range lines {
		for _, sp := range line {
			if file == nil {
				file = sp.File
			}
			if issue == nil {
				issue = sp.Issue
			}
		}
	}
	return file, issue
}
