package ini

import (
	"fmt"
	"slices"
	"strings"
)

// Section is a header line and every line up to the next header.
type Section struct {
	header string
	name   string
	body   []string
	line   int
}

// Setting is one top-level key. Nested holds the indented lines below it, which
// AWS uses for blocks such as `s3 =`.
type Setting struct {
	Key    string
	Value  string
	Nested []string

	start, end int
}

// Text is the whole value, nested lines included.
func (s Setting) Text() string {
	if len(s.Nested) == 0 {
		return s.Value
	}
	return strings.Join(append([]string{s.Value}, s.Nested...), "\n")
}

func (s Setting) equal(other Setting) bool { return s.Key == other.Key && s.Text() == other.Text() }

// Name is the header text between the brackets, exactly as written.
func (s *Section) Name() string { return s.name }

// Lines is the section as text, header first, without line endings.
func (s *Section) Lines() []string {
	out := []string{strings.TrimRight(s.header, "\r\n")}
	for _, line := range s.body {
		out = append(out, strings.TrimRight(line, "\r\n"))
	}
	return out
}

// Line is where the header sits in the file it was parsed from, from 1. It stays
// with the section through edits, and is 0 for a section added since.
func (s *Section) Line() int { return s.line }

// NestedUnder gives, for each of Lines, the setting it continues, or "".
func (s *Section) NestedUnder() []string {
	out := make([]string, len(s.body)+1)
	for _, setting := range s.Settings() {
		for i := setting.start + 1; i < setting.end; i++ {
			out[i+1] = setting.Key
		}
	}
	return out
}

// Rename rewrites the header, keeping whatever followed the closing bracket.
func (s *Section) Rename(name string) {
	open, end := strings.Index(s.header, "["), strings.LastIndex(s.header, "]")
	s.header = s.header[:open+1] + name + s.header[end:]
	s.name = name
}

// Settings returns the top-level keys in order. A repeated key appears twice.
func (s *Section) Settings() []Setting {
	var out []Setting
	var scan scanner
	for i, line := range s.body {
		switch scan.next(line) {
		case nestedLine:
			last := &out[len(out)-1]
			last.Nested = append(last.Nested, strings.TrimSpace(line))
			last.end = i + 1
		case settingLine:
			key, value, _ := splitSetting(line)
			out = append(out, Setting{Key: key, Value: value, start: i, end: i + 1})
		}
	}
	return out
}

// Get returns a setting by its lower-case key.
func (s *Section) Get(key string) (Setting, bool) {
	settings := s.Settings()
	i := slices.IndexFunc(settings, func(x Setting) bool { return x.Key == key })
	if i < 0 {
		return Setting{}, false
	}
	return settings[i], true
}

// Set changes a value in place, or adds the key after the last setting. Nested
// lines are part of the old value, so they go.
func (s *Section) Set(key, value string) {
	if existing, ok := s.Get(key); ok {
		line := s.body[existing.start]
		eq := strings.IndexAny(line, "=:")
		after := line[eq+1:]
		lead := after[:len(after)-len(strings.TrimLeft(after, " \t"))]
		if strings.TrimSpace(after) == "" {
			lead = " "
		}
		s.body[existing.start] = line[:eq+1] + lead + value + lineEnding(line)
		s.body = slices.Delete(s.body, existing.start+1, existing.end)
		return
	}
	s.insertSetting([]string{key + " = " + value})
}

// CopyFrom adds a setting exactly as another section wrote it, nested lines
// included.
func (s *Section) CopyFrom(other *Section, key string) {
	setting, ok := other.Get(key)
	if !ok {
		return
	}
	s.Delete(key)
	margin := indentation(other.body[setting.start])
	var lines []string
	for _, line := range other.body[setting.start:setting.end] {
		lines = append(lines, strings.TrimRight(strings.TrimPrefix(line, margin), "\r\n"))
	}
	s.insertSetting(lines)
}

func (s *Section) insertSetting(lines []string) {
	eol := lineEnding(s.header)
	if eol == "" {
		eol = "\n"
	}
	s.header = withEOL(s.header, eol)
	at, margin := 0, ""
	if settings := s.Settings(); len(settings) > 0 {
		last := settings[len(settings)-1]
		at, margin = last.end, indentation(s.body[last.start])
		s.body[at-1] = withEOL(s.body[at-1], eol)
	}
	ended := make([]string, len(lines))
	for i, line := range lines {
		ended[i] = margin + line + eol
	}
	s.body = slices.Insert(s.body, at, ended...)
}

// Delete removes a key and its nested lines, reporting whether it was there.
func (s *Section) Delete(key string) bool {
	setting, ok := s.Get(key)
	if !ok {
		return false
	}
	s.body = slices.Delete(s.body, setting.start, setting.end)
	return true
}

// Spent reports whether nothing is left in the section worth keeping: no
// settings, and no comments of its own.
func (s *Section) Spent() bool {
	own := s.body[:len(s.body)-len(s.trailingComments())]
	return !slices.ContainsFunc(own, func(line string) bool { return !isBlank(line) })
}

func (s *Section) problems() []Problem {
	var out []Problem
	seen := map[string]bool{}
	var scan scanner
	for i, line := range s.body {
		at := s.line + i + 1
		switch scan.next(line) {
		case unreadableLine:
			out = append(out, Problem{Line: at, Message: "expected `key = value`"})
		case settingLine:
			key, _, _ := splitSetting(line)
			if seen[key] {
				out = append(out, Problem{Line: at, Message: fmt.Sprintf("%s is repeated in [%s]", key, s.name)})
			}
			seen[key] = true
		}
	}
	return out
}

// trailingComments is the comment block touching the next header, with the blank
// line that separates it from what came before.
func (s *Section) trailingComments() []string {
	start := len(s.body)
	for start > 0 && isComment(s.body[start-1]) {
		start--
	}
	if start == len(s.body) || start == 0 || !isBlank(s.body[start-1]) {
		return nil
	}
	return slices.Clone(s.body[start:])
}

// takeCommentsForNext removes and returns the comments touching the next header.
// Without a blank line above them they could belong to either section, and
// keeping them where they are is the choice that loses nothing.
func (s *Section) takeCommentsForNext() []string {
	rest, taken := splitTouchingComments(s.body)
	s.body = rest
	return taken
}
