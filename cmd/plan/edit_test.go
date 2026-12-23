package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const editSource = "- [ ] Outside\n## Work\n- [ ] A\n  - [ ] B\n- [x] Same\n- [ ] Same\n"

// runEdit applies one edit to a fresh copy of editSource and returns the
// file below its heading, and the text of the focused task.
func runEdit(t *testing.T, fields string) (body, focus string, err error) {
	t.Helper()
	env(t, "")
	path := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(path, []byte(editSource), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = run([]string{"edit", `{"path":"` + path + `","section":"work",` + fields + `}`}, &out)
	src, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	_, body, _ = strings.Cut(string(src), "## Work\n")
	if err != nil {
		return body, "", err
	}
	var got planJSON
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output %q: %v", out.String(), err)
	}
	if got.Focus != nil {
		focus = got.Tasks[*got.Focus].Text
	}
	return body, focus, nil
}

func TestEdit(t *testing.T) {
	tests := []struct{ name, fields, want, focus string }{
		{"toggle on", `"op":"toggle","task":"A","nth":0,"state":"done"`,
			"- [x] A\n  - [ ] B\n- [x] Same\n- [ ] Same\n", "A"},
		{"toggle off", `"op":"toggle","task":"Same","nth":0,"state":"done"`,
			"- [ ] A\n  - [ ] B\n- [ ] Same\n- [ ] Same\n", "Same"},
		{"set is not a toggle", `"op":"set","task":"Same","nth":0,"state":"done"`,
			"- [ ] A\n  - [ ] B\n- [x] Same\n- [ ] Same\n", "Same"},
		{"set by search", `"op":"set","task":"b","state":"in_progress"`,
			"- [ ] A\n  - [~] B\n- [x] Same\n- [ ] Same\n", "B"},
		{"the second duplicate", `"op":"toggle","task":"Same","nth":1,"state":"in_progress"`,
			"- [ ] A\n  - [ ] B\n- [x] Same\n- [~] Same\n", "Same"},
		{"add after", `"op":"add","task":"A","nth":0,"text":"- New"`,
			"- [ ] A\n  - [ ] B\n- [ ] - New\n- [x] Same\n- [ ] Same\n", "- New"},
		{"add under", `"op":"add","task":"A","nth":0,"text":"New","child":true`,
			"- [ ] A\n  - [ ] B\n  - [ ] New\n- [x] Same\n- [ ] Same\n", "New"},
		{"add at the end", `"op":"add","text":"New"`,
			"- [ ] A\n  - [ ] B\n- [x] Same\n- [ ] Same\n- [ ] New\n", "New"},
		{"text", `"op":"text","task":"B","nth":0,"text":"B2"`,
			"- [ ] A\n  - [ ] B2\n- [x] Same\n- [ ] Same\n", "B2"},
		{"delete takes the subtasks", `"op":"delete","task":"A","nth":0`,
			"- [x] Same\n- [ ] Same\n", ""},
		{"move", `"op":"move","task":"A","nth":0,"delta":1`,
			"- [x] Same\n- [ ] A\n  - [ ] B\n- [ ] Same\n", "A"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, focus, err := runEdit(t, tt.fields)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want || focus != tt.focus {
				t.Fatalf("file:\n%s\nwant:\n%s\nfocus %q, want %q", got, tt.want, focus, tt.focus)
			}
		})
	}
}

func TestEditErrorsLeaveTheFileAlone(t *testing.T) {
	tests := []struct{ name, fields, want string }{
		{"no such task", `"op":"delete","task":"Gone","nth":0`, "not found"},
		{"outside the section", `"op":"delete","task":"Outside","nth":0`, "not found"},
		{"ambiguous search", `"op":"set","task":"same","state":"done"`, "matches 2 items"},
		{"bad state", `"op":"set","task":"A","state":"finished"`, "use todo, in_progress, or done"},
		{"bad op", `"op":"explode","task":"A"`, "unknown op"},
		{"empty text", `"op":"add","text":" "`, "empty"},
		{"unknown field", `"op":"delete","task":"A","nht":0`, "nht"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := runEdit(t, tt.fields)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if _, want, _ := strings.Cut(editSource, "## Work\n"); got != want {
				t.Fatalf("file changed:\n%s", got)
			}
		})
	}
}
