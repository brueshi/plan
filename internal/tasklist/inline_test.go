package tasklist

import (
	"reflect"
	"testing"
)

func TestInline(t *testing.T) {
	const url = "https://a.b/c"
	tests := []struct {
		in   string
		want []Span
	}{
		{"", []Span{}},
		{"plain", []Span{{Text: "plain"}}},
		{"run `go test` now", []Span{{Text: "run "}, {Text: "go test", Code: true}, {Text: " now"}}},
		{"`` a`b ``", []Span{{Text: "a`b", Code: true}}},
		{"**Stage 1:** go", []Span{{Text: "Stage 1:", Bold: true}, {Text: " go"}}},
		{"**run `x**y`**", []Span{{Text: "run ", Bold: true}, {Text: "x**y", Bold: true, Code: true}}},
		{"see [the `docs`](" + url + ").", []Span{{Text: "see "}, {Text: "the ", Link: url},
			{Text: "docs", Code: true, Link: url}, {Text: "."}}},
		{"**[x](" + url + ")**", []Span{{Text: "x", Bold: true, Link: url}}},
		{"[x](" + url + `_(d) "title")`, []Span{{Text: "x", Link: url + "_(d)"}}},
		{"at " + url + ", then (" + url + ").", []Span{{Text: "at "}, {Text: url, Link: url},
			{Text: ", then ("}, {Text: url, Link: url}, {Text: ")."}}},
		{"**" + url + "**", []Span{{Text: url, Bold: true, Link: url}}},
		{"é and 猫 **猫**", []Span{{Text: "é and 猫 "}, {Text: "猫", Bold: true}}},

		// A path has no meaning to a terminal, and a script is not a page.
		{"[view](internal/view.go)", []Span{{Text: "view", Target: "internal/view.go"}}},
		{"[x](javascript:alert)", []Span{{Text: "x", Target: "javascript:alert"}}},
		{"[x](https://a\x1b]8;;)", []Span{{Text: "x", Target: "https://a\x1b]8;;"}}},

		// Anything unfinished stays as written.
		{"2 ** 3 ** 4", []Span{{Text: "2 ** 3 ** 4"}}},
		{"a **b", []Span{{Text: "a **b"}}},
		{"a `b", []Span{{Text: "a `b"}}},
		{"****", []Span{{Text: "****"}}},
		{"[ ] and [x] and [](u)", []Span{{Text: "[ ] and [x] and [](u)"}}},
		{"arr[i](j k)", []Span{{Text: "arr[i](j k)"}}},
		{"__init__.py", []Span{{Text: "__init__.py"}}},
		{"xhttps://a.b", []Span{{Text: "xhttps://a.b"}}},
	}
	for _, tt := range tests {
		if got := Inline(tt.in); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Inline(%q)\n got %+v\nwant %+v", tt.in, got, tt.want)
		}
	}
}

// Whatever people type, parsing ends and loses no plain text.
func FuzzInline(f *testing.F) {
	for _, s := range []string{"**a `b** c`", "[a](b)", "``` ` **", "https://a.b)", "[[a](b)](c)", "*****a**"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if n, m := len(Plain(Inline(s))), len(s); n > m {
			t.Fatalf("%d bytes became %d", m, n)
		}
	})
}

func TestLines(t *testing.T) {
	text := "wrapped\nby hand\n\n\n- item **one**\n  goes on\n- two\nfirst  \nsecond\\\nthird\n" +
		"```sh\n\tgo **test**\n\n```\n\n"
	want := [][]Span{
		{{Text: "wrapped by hand"}},
		{},
		{{Text: "- item "}, {Text: "one", Bold: true}, {Text: " goes on"}},
		{{Text: "- two first"}},
		{{Text: "second"}},
		{{Text: "third"}},
		{{Text: "    go **test**", Code: true}},
	}
	if got := Lines(text); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if got := Lines(""); len(got) != 0 {
		t.Fatalf("no text gave %+v", got)
	}
}

func TestTitleAndIntro(t *testing.T) {
	tests := []struct{ name, src, section, title, intro string }{
		{"whole", "# Plan\n\nBranch x.\nMore.\n\nLater.\n- [ ] A\n", "", "Plan", "Branch x.\nMore."},
		{"no intro", "# Plan\n- [ ] A\n\nAfter\n", "", "Plan", ""},
		{"no heading", "Hello\n- [ ] A\n", "", "", "Hello"},
		{"front matter", "---\na: b\n---\n- [ ] A\n", "", "", ""},
		{"a lower heading only", "## Sub\ntext\n", "", "", ""},
		{"section", "# Plan\nTop\n## Work\nBelow\n- [ ] A\n# Next\n", "work", "Plan", "Below"},
		{"nearest", "# One\n# Two\n## Work\n- [ ] A\n", "work", "Two", ""},
		{"the heading itself", "# Plan\nTop\n- [ ] A\n", "plan", "Plan", "Top"},
		{"empty", "", "", "", ""},
	}
	for _, tt := range tests {
		d := Parse([]byte(tt.src))
		sec := mustSection(t, d, tt.section)
		if got := d.Title(sec); got != tt.title {
			t.Errorf("%s: title %q, want %q", tt.name, got, tt.title)
		}
		if got := d.Intro(sec); got != tt.intro {
			t.Errorf("%s: intro %q, want %q", tt.name, got, tt.intro)
		}
	}
}
