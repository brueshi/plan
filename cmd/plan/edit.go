package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/brueshi/plan/internal/active"
	"github.com/brueshi/plan/internal/tasklist"
)

// editRequest is one change to a plan. The Rex block sends it, so that
// its edits take the same lock as every other writer's. It is not in the
// usage text because people and agents edit the file.
type editRequest struct {
	Path    string `json:"path"`
	Section string `json:"section"`
	Op      string `json:"op"` // toggle, set, add, text, delete, move

	// Task names the task to change. With Nth it is the task's whole
	// text, and Nth says which duplicate. Without Nth it is a search
	// that has to match one task.
	Task string `json:"task"`
	Nth  *int   `json:"nth"`

	State string `json:"state"` // toggle, set
	Text  string `json:"text"`  // add, text
	Child bool   `json:"child"` // add: under Task, not after it
	Delta int    `json:"delta"` // move: -1 is up, 1 is down
}

// edit makes the change and prints the plan as plan json does, with the
// task to focus.
func edit(w io.Writer, arg string) error {
	var req editRequest
	dec := json.NewDecoder(strings.NewReader(arg))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return fmt.Errorf("reading the edit: %w", err)
	}
	if req.Path == "" {
		return errors.New("the edit names no path")
	}

	doc, focus, err := tasklist.Edit(req.Path, req.Section, req.apply)
	if err != nil {
		return err
	}
	out, err := newPlanJSON(active.Target{Path: req.Path, Section: req.Section}, doc)
	if err != nil {
		return err
	}
	if focus != nil {
		out.Focus = indexOf(out.Tasks, *focus)
	}
	return json.NewEncoder(w).Encode(out)
}

func (r editRequest) apply(d *tasklist.Document, sec tasklist.Section) (*tasklist.Item, error) {
	if r.Op == "add" && r.Task == "" {
		added, err := d.Append(sec, r.Text)
		return &added, err
	}
	it, err := r.find(d, sec)
	if err != nil {
		return nil, err
	}

	switch r.Op {
	case "toggle", "set":
		state, err := parseStateName(r.State)
		if err != nil {
			return nil, err
		}
		// Compare with the fresh read, not
		// with what the block last drew.
		if r.Op == "toggle" && it.State == state {
			state = tasklist.Todo
		}
		return &it, d.SetState(it, state)
	case "add":
		added, err := d.Insert(it, r.Text, r.Child)
		return &added, err
	case "text":
		edited, err := d.SetText(it, r.Text)
		return &edited, err
	case "delete":
		return nil, d.Delete(it)
	case "move":
		moved, err := d.Move(it, r.Delta)
		return &moved, err
	}
	return nil, fmt.Errorf("unknown op %q", r.Op)
}

func (r editRequest) find(d *tasklist.Document, sec tasklist.Section) (tasklist.Item, error) {
	if r.Nth != nil {
		return d.Locate(sec, tasklist.Ref{Text: r.Task, Occurrence: *r.Nth})
	}
	return d.Find(sec, r.Task)
}

func indexOf(tasks []taskJSON, ref tasklist.Ref) *int {
	seen := 0
	for i, t := range tasks {
		if t.Text != ref.Text {
			continue
		}
		if seen == ref.Occurrence {
			return &i
		}
		seen++
	}
	return nil
}

func parseStateName(name string) (tasklist.State, error) {
	for _, s := range []tasklist.State{tasklist.Todo, tasklist.InProgress, tasklist.Done} {
		if stateName(s) == name {
			return s, nil
		}
	}
	return 0, fmt.Errorf("unknown state %q: use todo, in_progress, or done", name)
}
