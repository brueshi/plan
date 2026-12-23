package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/brueshi/plan/internal/active"
	"github.com/brueshi/plan/internal/files"
	"github.com/brueshi/plan/internal/issues"
	"github.com/brueshi/plan/internal/tasklist"
)

// planJSON is the plan as other programs read it. The Rex block in
// contrib/rex draws from it, so a renamed field breaks that block.
type planJSON struct {
	Path    string     `json:"path"`
	Section string     `json:"section,omitempty"`
	Title   string     `json:"title"`
	Intro   [][]span   `json:"intro,omitempty"` // lines of the opening paragraph
	Done    int        `json:"done"`
	Total   int        `json:"total"`
	Tasks   []taskJSON `json:"tasks"`

	// Focus is the index in Tasks of the task an edit
	// touched. It is left out when there is none.
	Focus *int `json:"focus,omitempty"`
}

type taskJSON struct {
	Text  string `json:"text"`
	State string `json:"state"`
	Depth int    `json:"depth"`
	Notes string `json:"notes,omitempty"`

	// The same text and notes, parsed for drawing. Spans is left
	// out when the text has no styles.
	Spans     []span   `json:"spans,omitempty"`
	NoteLines [][]span `json:"note_lines,omitempty"`

	// The first file and the first issue that the text or the notes name.
	File  *files.Ref    `json:"file,omitempty"`
	Issue *issues.Issue `json:"issue,omitempty"`
}

// writeJSON prints the plan that args name. It prints null when there
// is no plan: a program that polls needs to tell that from a failure.
func writeJSON(w io.Writer, session string, args []string) error {
	t, err := resolve(session, args)
	if errors.Is(err, active.ErrNoPlan) {
		return json.NewEncoder(w).Encode(nil)
	}
	if err != nil {
		return err
	}
	doc, err := tasklist.Load(t.Path)
	if err != nil {
		return err
	}
	out, err := newPlanJSON(t, doc)
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(out)
}

func newPlanJSON(t active.Target, doc *tasklist.Document) (planJSON, error) {
	sec, err := doc.Section(t.Section)
	if err != nil {
		return planJSON{}, err
	}
	// The reader may run in another directory.
	path, err := filepath.Abs(t.Path)
	if err != nil {
		return planJSON{}, err
	}
	out := planJSON{
		Path:    path,
		Section: sec.Heading,
		Title:   title(doc, sec, path),
		Tasks:   []taskJSON{},
	}
	links, err := newLinker(path)
	if err != nil {
		return planJSON{}, err
	}
	out.Intro = links.lines(doc.Intro(sec))
	out.Done, out.Total = doc.Progress(sec)
	for _, it := range doc.Items(sec) {
		task := taskJSON{
			Text:      it.Text,
			State:     stateName(it.State),
			Depth:     it.Depth,
			Notes:     doc.Notes(it),
			Spans:     links.spans(tasklist.Inline(it.Text)),
			NoteLines: links.lines(doc.Notes(it)),
		}
		task.File, task.Issue = firstLinks(append([][]span{task.Spans}, task.NoteLines...))
		if len(task.Spans) == 1 && task.Spans[0] == (span{Span: tasklist.Span{Text: it.Text}}) {
			task.Spans = nil
		}
		out.Tasks = append(out.Tasks, task)
	}

	// A short name needs every file that the plan names.
	links.shorten(out.Intro)
	for _, task := range out.Tasks {
		links.shorten([][]span{task.Spans})
		links.shorten(task.NoteLines)
	}
	return out, nil
}

// title names a plan by its top-level heading, or
// by its file when it has none, and by its section.
func title(doc *tasklist.Document, sec tasklist.Section, path string) string {
	heading := doc.Title(sec)
	name := tasklist.Plain(tasklist.Inline(heading))
	if name == "" {
		name = filepath.Base(path)
	}
	if sec.Heading != "" && sec.Heading != heading {
		name += " › " + tasklist.Plain(tasklist.Inline(sec.Heading))
	}
	return name
}

// fileBases are the folders that a path in a plan can start from: where
// the reader works, which is what plan files searches, then the plan's own.
func fileBases(planPath string) ([]string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(planPath)
	return []string{files.Root(cwd), cwd, files.Root(dir), dir}, nil
}

// mentionsJSON is what a task can name.
type mentionsJSON struct {
	Files  []string       `json:"files"`
	Issues []issues.Issue `json:"issues"`
	// Problem says why one of the two is empty.
	Problem string `json:"problem,omitempty"`
}

// listFiles prints the files and the open issues that a task can name. The
// Rex block lists them after an @. Like edit, it is not in the usage text.
func listFiles(ctx context.Context, w io.Writer) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	out := mentionsJSON{Files: []string{}, Issues: []issues.Issue{}}
	set, issuesErr := loadIssues()
	if issuesErr == nil {
		for _, i := range set.All {
			if i.Open() {
				out.Issues = append(out.Issues, i)
			}
		}
	}
	// Outside a repo there are no files, but there can be issues.
	found, filesErr := files.List(ctx, cwd)
	if filesErr == nil {
		out.Files = found
	}
	if err := errors.Join(filesErr, issuesErr); err != nil {
		if len(out.Files) == 0 && len(out.Issues) == 0 {
			return err
		}
		out.Problem = err.Error()
	}
	return json.NewEncoder(w).Encode(out)
}

func stateName(s tasklist.State) string {
	switch s {
	case tasklist.Done:
		return "done"
	case tasklist.InProgress:
		return "in_progress"
	}
	return "todo"
}
