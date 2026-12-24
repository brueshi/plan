package issues

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func load(t *testing.T, src string) (*Set, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), File)
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

const saved = `{"version":1,"fetchedAt":5,"issues":[
	{"id":"ABC-20","title":"Search\u001b[31m for\n notes","status":"In Progress","type":"started","url":"https://linear.app/a/issue/ABC-20/search"},
	{"id":"ABC-2","title":"Blog","status":"Done","type":"completed","url":"https://linear.app/a/issue/ABC-2/blog"},
	{"id":"OPS-7","title":"Jira","status":"Open","type":"unstarted","url":"https://acme.atlassian.net/browse/OPS-7?focus=1#c"},
	{"id":"ABC-3","title":"Not secure","type":"started","url":"http://linear.app/a/issue/ABC-3"},
	{"id":"ABC-4","title":"A file","type":"started","url":"file:///etc/passwd"},
	{"id":"ABC-5","title":"A script","type":"started","url":"javascript:alert(1)"},
	{"id":"ABC-6","title":"No host","type":"started","url":"https:///x"},
	{"id":"ABC-7","title":"A space","type":"started","url":"https://a.b/x y"},
	{"id":"ABC-8","title":"A control character","type":"started","url":"https://a.b/\u001b"},
	{"id":"ABC-9","title":"A user","type":"started","url":"https://linear.app@evil.example/x"},
	{"id":"--help","title":"Bad ID","type":"started","url":"https://linear.app/a/issue/x"}]}`

func TestLoad(t *testing.T) {
	s, err := load(t, saved)
	if err != nil {
		t.Fatal(err)
	}
	want := []Issue{
		{"ABC-20", "Search [31m for notes", "In Progress", "started", "https://linear.app/a/issue/ABC-20/search"},
		{"ABC-2", "Blog", "Done", "completed", "https://linear.app/a/issue/ABC-2/blog"},
		{"OPS-7", "Jira", "Open", "unstarted", "https://acme.atlassian.net/browse/OPS-7?focus=1#c"},
	}
	if !reflect.DeepEqual(s.All, want) {
		t.Fatalf("got  %+v\nwant %+v", s.All, want)
	}
	if !s.All[0].Open() || s.All[1].Open() {
		t.Error("a completed issue is the closed one")
	}
}

func TestLoadWithoutAFile(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), File))
	if err != nil || len(s.All) != 0 || s.Scan("ABC-20") != nil {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestLoadRefusesWhatItCannotRead(t *testing.T) {
	for src, want := range map[string]string{
		`{"version":2,"issues":[]}`: "version 2",
		`{"version":1,`:             "reading",
	} {
		if _, err := load(t, src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", src, err, want)
		}
	}
}

func TestScan(t *testing.T) {
	s, err := load(t, saved)
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string][]string{
		"Write ABC-20, then (ABC-2).":             {"ABC-20", "ABC-2"},
		"ABC-20":                                  {"ABC-20"},
		"UTF-8 and ABC-999":                       nil,
		"abc-20 XABC-20 ABC-201 feat/ABC-20":      nil,
		"ABC-20-search ABC-2_x https://x/ABC-2/y": nil,
		"": nil,
	} {
		var got []string
		for _, f := range s.Scan(text) {
			got = append(got, text[f.Start:f.End])
			if f.Issue.ID != text[f.Start:f.End] {
				t.Errorf("%q is %s", text[f.Start:f.End], f.Issue.ID)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Scan(%q) = %q, want %q", text, got, want)
		}
	}
}
