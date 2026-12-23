package tasklist

import (
	"net/url"
	"regexp"
	"strings"
)

// Span is a run of text in one style. Readers draw spans, so
// that this package is the only one that parses markdown.
type Span struct {
	Text string `json:"text"`
	Bold bool   `json:"bold,omitempty"`
	Code bool   `json:"code,omitempty"`
	Link string `json:"link,omitempty"` // a web or mail address

	// Target is what a link points to when it is no such
	// address, such as a path. The reader decides what it is.
	Target string `json:"-"`
}

var (
	// (text)(target), with an optional title that is ignored.
	linkTargetRe = regexp.MustCompile(`^\(<?([^\s<>()]*(?:\([^\s<>()]*\)[^\s<>()]*)*)>?(?:[ \t]+"[^"]*")?\)`)
	bareURLRe    = regexp.MustCompile("^https?://[^\\s<>\"`]+")
)

// Inline parses bold, code, links, and bare web addresses. Anything
// else, such as an unclosed marker, stays as it is written.
func Inline(s string) []Span {
	return appendInline([]Span{}, s, Span{})
}

// Plain is the text of spans without their styles.
func Plain(spans []Span) string {
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.Text)
	}
	return b.String()
}

// appendInline parses s, whose spans all have the style of outer.
func appendInline(out []Span, s string, outer Span) []Span {
	add := func(sp Span) {
		if sp.Text == "" {
			return
		}
		if n := len(out); n > 0 && sameStyle(out[n-1], sp) {
			out[n-1].Text += sp.Text
			return
		}
		out = append(out, sp)
	}
	styled := func(text string) Span {
		sp := outer
		sp.Text = text
		return sp
	}

	from := 0 // start of the text not added yet
	for i := 0; i < len(s); {
		skip := 1
		switch rest := s[i:]; {
		case rest[0] == '`':
			code, size, ok := codeSpan(rest)
			skip = size
			if !ok {
				break
			}
			add(styled(s[from:i]))
			sp := styled(code)
			sp.Code = true
			add(sp)
			from = i + size
		case strings.HasPrefix(rest, "**") && !outer.Bold:
			inner, size, ok := boldSpan(rest)
			skip = size
			if !ok {
				break
			}
			add(styled(s[from:i]))
			bold := outer
			bold.Bold = true
			out = appendInline(out, inner, bold)
			from = i + size
		case rest[0] == '[' && outer.Link == "" && outer.Target == "":
			label, target, size, ok := linkSpan(rest)
			if !ok {
				break
			}
			skip = size
			add(styled(s[from:i]))
			link := outer
			if link.Link = webAddress(target); link.Link == "" {
				link.Target = target
			}
			out = appendInline(out, label, link)
			from = i + size
		case outer.Link == "" && outer.Target == "" && (i == 0 || !isWord(s[i-1])):
			addr := bareURL(rest)
			if addr == "" {
				break
			}
			skip = len(addr)
			add(styled(s[from:i]))
			sp := styled(addr)
			sp.Link = webAddress(addr)
			add(sp)
			from = i + skip
		}
		i += skip
	}
	add(styled(s[from:]))
	return out
}

func sameStyle(a, b Span) bool {
	a.Text, b.Text = "", ""
	return a == b
}

// codeSpan reads the code span s starts with. size is the span's
// length, or that of its opening backticks when nothing closes them.
func codeSpan(s string) (code string, size int, ok bool) {
	ticks := countPrefix(s, '`')
	for i := ticks; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		n := countPrefix(s[i:], '`')
		if n != ticks {
			i += n
			continue
		}
		code = s[ticks:i]
		// One space of padding lets code start with a backtick.
		if len(code) > 2 && code[0] == ' ' && code[len(code)-1] == ' ' {
			code = code[1 : len(code)-1]
		}
		return code, i + n, true
	}
	return "", ticks, false
}

// boldSpan reads the **bold** span s starts with.
func boldSpan(s string) (inner string, size int, ok bool) {
	if len(s) < 5 || s[2] == ' ' || s[2] == '*' {
		return "", countPrefix(s, '*'), false
	}
	for i := 2; i < len(s); {
		switch {
		case s[i] == '`':
			_, n, _ := codeSpan(s[i:])
			i += n
		case strings.HasPrefix(s[i:], "**") && s[i-1] != ' ':
			return s[2:i], i + 2, true
		default:
			i++
		}
	}
	return "", 2, false
}

// linkSpan reads the [label](target) s starts with.
func linkSpan(s string) (label, target string, size int, ok bool) {
	depth := 0
	for i := 0; i < len(s); {
		switch s[i] {
		case '`':
			_, n, _ := codeSpan(s[i:])
			i += n
			continue
		case '[':
			depth++
		case ']':
			depth--
		}
		i++
		if depth > 0 {
			continue
		}
		m := linkTargetRe.FindStringSubmatch(s[i:])
		if m == nil || i == 2 {
			return "", "", 0, false
		}
		return s[1 : i-1], m[1], i + len(m[0]), true
	}
	return "", "", 0, false
}

// bareURL returns the web address s starts with, without the
// punctuation of the sentence around it.
func bareURL(s string) string {
	addr := bareURLRe.FindString(s)
	for addr != "" {
		last := addr[len(addr)-1]
		if last == ')' && strings.Count(addr, "(") >= strings.Count(addr, ")") {
			break
		}
		if !strings.ContainsRune(".,;:!?'*)", rune(last)) {
			break
		}
		addr = addr[:len(addr)-1]
	}
	return addr
}

// webAddress returns target if a terminal can open it safely: a path
// has no meaning there, and a control character could end the link.
func webAddress(target string) string {
	u, err := url.Parse(target)
	if err != nil {
		return ""
	}
	switch u.Scheme {
	case "http", "https", "mailto":
		return target
	}
	return ""
}

func countPrefix(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// Lines parses a block of markdown, such as notes, into lines to draw.
// As on GitHub, the lines of a paragraph join into one. List items and
// code keep their own lines, and an empty line is an empty list.
func Lines(text string) [][]Span {
	out := [][]Span{}
	para := ""
	flush := func() {
		if para != "" {
			out = append(out, Inline(para))
			para = ""
		}
	}
	fence := ""
	for _, l := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(l)
		switch {
		case fence != "":
			if closesFence(l, fence) {
				fence = ""
				continue
			}
			line := []Span{}
			if l != "" {
				// A tab has no fixed width once the line is indented.
				line = append(line, Span{Text: strings.ReplaceAll(l, "\t", "    "), Code: true})
			}
			out = append(out, line)
			continue
		case fenceRe.MatchString(l):
			flush()
			fence = fenceRe.FindStringSubmatch(l)[2]
			continue
		case trimmed == "":
			flush()
			if n := len(out); n > 0 && len(out[n-1]) > 0 {
				out = append(out, []Span{})
			}
			continue
		case listItemRe.MatchString(l):
			flush()
			para = strings.TrimRight(l, " \t")
		case para == "":
			para = trimmed
		default:
			para += " " + trimmed
		}
		// Two spaces or a backslash at the end break the line.
		if strings.HasSuffix(l, "  ") {
			flush()
		} else if strings.HasSuffix(para, `\`) {
			para = strings.TrimSuffix(para, `\`)
			flush()
		}
	}
	flush()
	for n := len(out); n > 0 && len(out[n-1]) == 0; n-- {
		out = out[:n-1]
	}
	return out
}
