package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// env gives each test its own state dir and Rex session,
// and a working directory with no plan in it.
func env(t *testing.T, session string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("REX_SESSION", session)
	t.Setenv("REX_BLOCK", "") // never ask the real Rex
	t.Chdir(t.TempDir())
}

func runOK(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(args, &out); err != nil {
		t.Fatalf("plan %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(out.String())
}

func TestNewMakesTheScratchPlanActive(t *testing.T) {
	env(t, "session:test")
	path := runOK(t, "new", "Auth", "refactor")
	if !strings.HasSuffix(path, "-auth-refactor.md") {
		t.Fatalf("path %q", path)
	}
	if got := runOK(t, "which"); got != path {
		t.Fatalf("which = %q, want the new scratch plan %q", got, path)
	}
}

func TestUseThenWhich(t *testing.T) {
	env(t, "session:test")
	plan := filepath.Join(t.TempDir(), "design.md")
	if err := os.WriteFile(plan, []byte("## Rollout\n- [ ] A\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	runOK(t, "use", plan+"#rollout")
	if got := runOK(t, "which"); got != plan+"#rollout" {
		t.Fatalf("which = %q", got)
	}
	if err := run([]string{"use", plan + "#missing"}, &bytes.Buffer{}); err == nil {
		t.Fatal("use accepted a heading that isn't there")
	}
}

func TestWhichWithoutAPlanExplainsWhatToDo(t *testing.T) {
	env(t, "session:test")
	err := run([]string{"which"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), `plan new "Title"`) {
		t.Fatalf("err = %v, want guidance on starting a plan", err)
	}
}

func TestNewOutsideRexStillCreates(t *testing.T) {
	env(t, "")
	path := runOK(t, "new", "Loose")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("scratch plan not created: %v", err)
	}
}

func TestHelp(t *testing.T) {
	if out := runOK(t, "--help"); !strings.Contains(out, "plan use FILE") {
		t.Fatalf("help = %q", out)
	}
}

func TestJSON(t *testing.T) {
	env(t, "session:test")
	if got := runOK(t, "json"); got != "null" {
		t.Fatalf("with no plan: %s, want null", got)
	}

	plan := filepath.Join(t.TempDir(), "design.md")
	src := "- [ ] Outside\n## Rollout\n- [x] A\n  - [~] B\n- [ ] C\n  one\n  two\n"
	if err := os.WriteFile(plan, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, "use", plan+"#rollout")
	want := `{"path":"` + plan + `","section":"Rollout","title":"design.md › Rollout","done":1,"total":3,` +
		`"tasks":[{"text":"A","state":"done","depth":0},` +
		`{"text":"B","state":"in_progress","depth":1},` +
		`{"text":"C","state":"todo","depth":0,"notes":"one\ntwo","note_lines":[[{"text":"one two"}]]}]}`
	if got := runOK(t, "json"); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}

	// An empty plan has a list, not null, so readers can loop over it.
	if err := os.WriteFile(plan, []byte("## Rollout\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runOK(t, "json"); !strings.Contains(got, `"tasks":[]`) {
		t.Fatalf("empty plan: %s", got)
	}
	if err := run([]string{"json", plan + "#missing"}, &bytes.Buffer{}); err == nil {
		t.Fatal("json accepted a heading that isn't there")
	}
}

func TestJSONParsesTheMarkdownToDraw(t *testing.T) {
	env(t, "")
	plan := filepath.Join(t.TempDir(), "design.md")
	src := "# The `auth` plan\n\nBranch **x**.\n\n- [ ] Run `go test`\n"
	if err := os.WriteFile(plan, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got := runOK(t, "json", plan)
	for _, want := range []string{
		`"title":"The auth plan"`,
		`"intro":[[{"text":"Branch "},{"text":"x","bold":true},{"text":"."}]]`,
		`"text":"Run ` + "`go test`" + `"`,
		`"spans":[{"text":"Run "},{"text":"go test","code":true}]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
}

func TestJSONLinksTheFilesATaskNames(t *testing.T) {
	env(t, "")
	dir := t.TempDir()
	for name, src := range map[string]string{
		"a/view.go": "", "b/view.go": "", "a/main.go": "", "docs/my notes.md": "",
		"PLAN.md": "- [ ] I look at a/main.go:120, then stop\n" +
			"- [ ] Both `a/view.go` and b/view.go:7\n" +
			"- [ ] See [the entry](a/main.go) and `docs/my notes.md`\n" +
			"- [ ] Look\n  at a/main.go\n" +
			"- [ ] No gone.go\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var got planJSON
	if err := json.Unmarshal([]byte(runOK(t, "json", filepath.Join(dir, "PLAN.md"))), &got); err != nil {
		t.Fatal(err)
	}

	// What is drawn, with [name -> file:line] for a link.
	draw := func(line []span) string {
		var b strings.Builder
		for _, sp := range line {
			if sp.File == nil {
				b.WriteString(sp.Text)
				continue
			}
			rel, err := filepath.Rel(dir, sp.File.Path)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&b, "[%s -> %s:%d]", sp.Text, rel, sp.File.Line)
		}
		return b.String()
	}
	for i, want := range []string{
		"I look at [main.go:120 -> a/main.go:120], then stop",
		"Both [a/view.go -> a/view.go:0] and [b/view.go:7 -> b/view.go:7]",
		"See [the entry -> a/main.go:0] and [my notes.md -> docs/my notes.md:0]",
		"",
		"",
	} {
		if s := draw(got.Tasks[i].Spans); s != want {
			t.Errorf("task %d: %s\nwant %s", i, s, want)
		}
	}
	if !got.Tasks[1].Spans[1].Code {
		t.Error("a path in backticks is no longer code")
	}
	if s := draw(got.Tasks[3].NoteLines[0]); s != "at [main.go -> a/main.go:0]" {
		t.Errorf("notes: %s", s)
	}
	for i, want := range []string{"main.go", "view.go", "main.go", "main.go", ""} {
		f := got.Tasks[i].File
		if (f == nil) != (want == "") || f != nil && filepath.Base(f.Path) != want {
			t.Errorf("task %d opens %+v, want %q", i, f, want)
		}
	}
	if text := got.Tasks[0].Text; text != "I look at a/main.go:120, then stop" {
		t.Errorf("the text to edit changed: %q", text)
	}
}

func TestJSONLinksTheIssuesATaskNames(t *testing.T) {
	env(t, "")
	dir := filepath.Join(os.Getenv("XDG_STATE_HOME"), "plan")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, src string) {
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	saved := filepath.Join(dir, "linear-issues.json")
	write(saved, `{"version":1,"issues":[`+
		`{"id":"ABC-20","title":"Search","status":"In Progress","type":"started","url":"https://linear.app/a/issue/ABC-20/s"},`+
		`{"id":"ABC-2","title":"Blog","status":"Done","type":"completed","url":"https://linear.app/a/issue/ABC-2/b"}]}`)
	plan := filepath.Join(t.TempDir(), "p.md")
	write(plan, "- [ ] Write **ABC-20** in UTF-8\n- [ ] After\n  ABC-2 is out\n")

	got := runOK(t, "json", plan)
	for _, want := range []string{
		`"text":"Write **ABC-20** in UTF-8"`,
		`{"text":"ABC-20","bold":true,"issue":{"id":"ABC-20",`,
		`{"text":" (In Progress)","status":"started"},{"text":" in UTF-8"}`,
		`{"text":" (Done)","status":"completed"},{"text":" is out"}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
	// Outside a repo, the open issues are still listed.
	if got := runOK(t, "files"); !strings.Contains(got, `"files":[],"issues":[{"id":"ABC-20"`) ||
		strings.Contains(got, "ABC-2\"") || !strings.Contains(got, "no git repo") {
		t.Errorf("files: %s", got)
	}

	// A file that can't be read costs the links, not the plan.
	write(saved, `{"version":9}`)
	if got := runOK(t, "json", plan); strings.Contains(got, `"issue"`) || !strings.Contains(got, `"total":2`) {
		t.Errorf("with a bad file: %s", got)
	}
	if err := run([]string{"files"}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "version 9") {
		t.Errorf("files with a bad file: %v", err)
	}
}
