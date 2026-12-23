package main

import (
	"bytes"
	"encoding/json"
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

func TestJSONNamesTheTasksFile(t *testing.T) {
	env(t, "")
	dir := t.TempDir()
	for name, src := range map[string]string{
		"view.go": "",
		"PLAN.md": "- [ ] Fix view.go:12\n- [ ] Look\n  at view.go\n- [ ] No gone.go\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var got planJSON
	if err := json.Unmarshal([]byte(runOK(t, "json", filepath.Join(dir, "PLAN.md"))), &got); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "view.go")
	if f := got.Tasks[0].File; f == nil || f.Path != want || f.Line != 12 {
		t.Errorf("from the text: %+v", f)
	}
	if f := got.Tasks[1].File; f == nil || f.Path != want || f.Line != 0 {
		t.Errorf("from the notes: %+v", f)
	}
	if f := got.Tasks[2].File; f != nil {
		t.Errorf("a file that isn't there: %+v", *f)
	}
}
