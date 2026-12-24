// Package issues reads the issues that a plan can name, from Linear or
// another tracker. Another program saves them to a file, so plan never
// signs in to a tracker.
package issues

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode"
)

// File is the name of the file in plan's state directory. It is named
// for the first tracker, but takes issues from any.
const File = "linear-issues.json"

const version = 1

// Issue is one issue as it was when the file was saved.
type Issue struct {
	ID     string `json:"id"` // ABC-20
	Title  string `json:"title"`
	Status string `json:"status"` // the team's own word, such as In Review
	Type   string `json:"type"`   // Linear's word for the kind of status
	URL    string `json:"url"`
}

// Open reports whether there is still work to do on the issue.
func (i Issue) Open() bool {
	switch i.Type {
	case "completed", "canceled", "duplicate":
		return false
	}
	return true
}

// Set is the saved issues, in the order of the file.
type Set struct {
	All  []Issue
	byID map[string]*Issue
}

var (
	idRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*-[0-9]+$`)
	// An ID in text. What is next to it decides if it is a whole word.
	inTextRe = regexp.MustCompile(`[A-Z][A-Z0-9]*-[0-9]+`)
)

// Load reads the file at path. No file is an empty set: most people
// have no program that saves one.
func Load(path string) (*Set, error) {
	src, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Set{}, nil
	}
	if err != nil {
		return nil, err
	}
	var saved struct {
		Version int     `json:"version"`
		Issues  []Issue `json:"issues"`
	}
	if err := json.Unmarshal(src, &saved); err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if saved.Version != version {
		return nil, fmt.Errorf("%s has version %d, and this plan reads version %d", path, saved.Version, version)
	}
	s := &Set{byID: map[string]*Issue{}}
	for _, i := range saved.Issues {
		// The block opens the link and draws the rest in a terminal.
		if !idRe.MatchString(i.ID) || !isPage(i.URL) {
			continue
		}
		i.Title, i.Status = clean(i.Title), clean(i.Status)
		s.All = append(s.All, i)
	}
	for n := range s.All {
		s.byID[s.All[n].ID] = &s.All[n]
	}
	return s, nil
}

// isPage reports whether link is a web page over HTTPS. The block hands it
// to the system to open, so nothing else will do. url.Parse refuses
// control characters.
func isPage(link string) bool {
	u, err := url.Parse(link)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil &&
		!strings.ContainsFunc(link, unicode.IsSpace)
}

func clean(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || !unicode.IsPrint(r)
	}), " ")
}

// Found is an issue named in text, and where in the text.
type Found struct {
	Issue      *Issue
	Start, End int
}

// Scan finds the issues that text names by ID, in order. Only saved
// ones count, so UTF-8 is not mistaken for one.
func (s *Set) Scan(text string) []Found {
	if len(s.byID) == 0 {
		return nil
	}
	var out []Found
	for _, m := range inTextRe.FindAllStringIndex(text, -1) {
		issue := s.byID[text[m[0]:m[1]]]
		if issue == nil || m[0] > 0 && inWord(text[m[0]-1]) || m[1] < len(text) && inWord(text[m[1]]) {
			continue
		}
		out = append(out, Found{issue, m[0], m[1]})
	}
	return out
}

// inWord is true for what makes an ID a part of something longer,
// such as a branch name or a path.
func inWord(c byte) bool {
	return c == '-' || c == '_' || c == '/' || c >= 0x80 ||
		c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
