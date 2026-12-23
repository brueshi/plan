package main

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"

	"github.com/brueshi/plan/internal/active"
	"github.com/brueshi/plan/internal/tasklist"
)

// planJSON is the plan as other programs read it. The Rex block in
// contrib/rex draws from it, so a renamed field breaks that block.
type planJSON struct {
	Path    string     `json:"path"`
	Section string     `json:"section,omitempty"`
	Title   string     `json:"title"`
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
		Title:   filepath.Base(path),
		Tasks:   []taskJSON{},
	}
	if sec.Heading != "" {
		out.Title += " › " + sec.Heading
	}
	out.Done, out.Total = doc.Progress(sec)
	for _, it := range doc.Items(sec) {
		out.Tasks = append(out.Tasks, taskJSON{
			Text:  it.Text,
			State: stateName(it.State),
			Depth: it.Depth,
			Notes: doc.Notes(it),
		})
	}
	return out, nil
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
