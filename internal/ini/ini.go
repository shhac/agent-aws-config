// Package ini reads and edits the AWS shared config format without disturbing
// anything it was not asked to change.
//
// A Document is its original lines, and an untouched one renders back byte for
// byte. Nothing is normalised: comments, spacing, nested settings and unknown
// sections all survive an edit elsewhere in the file.
package ini

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Document is one parsed file.
type Document struct {
	preamble []string
	sections []*Section
}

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

// Problem is something that makes the AWS CLI reject the whole file.
type Problem struct {
	Line    int
	Message string
}

// Parse splits text into sections. It never fails: a file that AWS would reject
// is still readable here, and Problems says what is wrong with it.
func Parse(text string) *Document {
	d := &Document{}
	var scan scanner
	for i, line := range splitLines(text) {
		if kind := scan.next(line); kind == headerLine {
			name, _ := headerName(line)
			d.sections = append(d.sections, &Section{header: line, name: name, line: i + 1})
			continue
		}
		if len(d.sections) == 0 {
			d.preamble = append(d.preamble, line)
			continue
		}
		last := d.sections[len(d.sections)-1]
		last.body = append(last.body, line)
	}
	return d
}

// String renders the document. An unedited one equals the text it came from.
func (d *Document) String() string {
	var b strings.Builder
	for _, line := range d.preamble {
		b.WriteString(line)
	}
	for _, s := range d.sections {
		b.WriteString(s.header)
		for _, line := range s.body {
			b.WriteString(line)
		}
	}
	return b.String()
}

// Clone returns an independent copy, so an edit can be planned without touching
// the document it started from.
func (d *Document) Clone() *Document { return Parse(d.String()) }

// Intact reports whether the rendered text still reads back as this document.
// Indentation carries meaning, so a badly placed line could otherwise absorb
// the settings or the section below it.
func (d *Document) Intact() bool {
	reread := Parse(d.String())
	return slices.EqualFunc(d.sections, reread.sections, func(a, b *Section) bool {
		return a.name == b.name && slices.EqualFunc(a.Settings(), b.Settings(), Setting.equal)
	})
}

// Sections returns the sections in file order.
func (d *Document) Sections() []*Section { return slices.Clone(d.sections) }

// Problems lists what would make the AWS CLI refuse the file.
func (d *Document) Problems() []Problem {
	var out []Problem
	if i := slices.IndexFunc(d.preamble, func(line string) bool { return !isBlankOrComment(line) }); i >= 0 {
		out = append(out, Problem{Line: i + 1, Message: "text before the first section"})
	}
	seen := map[string]bool{}
	for _, s := range d.sections {
		if seen[s.name] {
			out = append(out, Problem{Line: s.line, Message: fmt.Sprintf("section [%s] is repeated", s.name)})
		}
		seen[s.name] = true
		out = append(out, s.problems()...)
	}
	return out
}

// Append adds a section to the end of the file, separated by a blank line.
func (d *Document) Append(name string) *Section { return d.insertAt(len(d.sections), name) }

// InsertAfter adds a section directly below another one.
func (d *Document) InsertAfter(after *Section, name string) *Section {
	return d.insertAt(slices.Index(d.sections, after)+1, name)
}

func (d *Document) insertAt(index int, name string) *Section {
	eol := d.eol()
	added := &Section{header: "[" + name + "]" + eol, name: name}
	hasNext := index < len(d.sections)
	if index > 0 {
		above := d.sections[index-1]
		if hasNext {
			added.body = append([]string{eol}, above.takeCommentsForNext()...)
		}
		above.header = withEOL(above.header, eol)
		above.body = separated(above.body, eol)
	} else {
		if len(d.preamble) > 0 {
			d.preamble = separated(d.preamble, eol)
		}
		if hasNext {
			added.body = []string{eol}
		}
	}
	d.sections = slices.Insert(d.sections, index, added)
	return added
}

// separated ends a run of lines with a blank one.
func separated(lines []string, eol string) []string {
	if len(lines) == 0 {
		return []string{eol}
	}
	last := len(lines) - 1
	lines[last] = withEOL(lines[last], eol)
	if isBlank(lines[last]) {
		return lines
	}
	return append(lines, eol)
}

// Remove deletes a section. Comments sitting directly above the next header
// describe that next section, so they stay.
func (d *Document) Remove(s *Section) {
	index := slices.Index(d.sections, s)
	if index < 0 {
		return
	}
	kept := s.trailingComments()
	if index < len(d.sections)-1 {
		kept = s.takeCommentsForNext()
	}
	d.sections = slices.Delete(d.sections, index, index+1)
	if len(kept) == 0 {
		return
	}
	if index == 0 {
		d.preamble = append(d.preamble, kept...)
		return
	}
	above := d.sections[index-1]
	above.body = append(above.body, kept...)
}

func (d *Document) eol() string {
	if len(d.sections) > 0 && strings.HasSuffix(d.sections[0].header, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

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

type lineKind int

const (
	quietLine lineKind = iota
	headerLine
	settingLine
	nestedLine
	unreadableLine
)

// scanner classifies lines the way Python's configparser does, because that is
// what the AWS CLI reads these files with. A line belongs to the setting above
// it only when it is indented further than that setting, so indentation alone
// does not make a line nested.
type scanner struct {
	inSetting bool
	indent    int
}

func (s *scanner) next(line string) lineKind {
	if isBlankOrComment(line) {
		return quietLine
	}
	indent := len(indentation(line))
	if s.inSetting && indent > s.indent {
		return nestedLine
	}
	s.indent = indent
	s.inSetting = false
	if _, ok := headerName(line); ok {
		return headerLine
	}
	if _, _, ok := splitSetting(line); !ok {
		return unreadableLine
	}
	s.inSetting = true
	return settingLine
}

// takeCommentsForNext removes and returns the comments touching the next header.
// Without a blank line above them they could belong to either section, and
// keeping them where they are is the choice that loses nothing.
func (s *Section) takeCommentsForNext() []string {
	start := len(s.body)
	for start > 0 && isComment(s.body[start-1]) {
		start--
	}
	taken := slices.Clone(s.body[start:])
	s.body = s.body[:start]
	return taken
}

var lineOf = regexp.MustCompile(`[^\r\n]*(\r\n|\r|\n)|[^\r\n]+$`)

// splitLines keeps line endings. A carriage return ends a line even by itself,
// as it does for the AWS CLI.
func splitLines(text string) []string { return lineOf.FindAllString(text, -1) }

func headerName(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "[") {
		return "", false
	}
	end := strings.LastIndex(trimmed, "]")
	if end < 2 {
		return "", false
	}
	return trimmed[1:end], true
}

func splitSetting(line string) (key, value string, ok bool) {
	at := strings.IndexAny(line, "=:")
	if at < 0 {
		return "", "", false
	}
	key = strings.ToLower(strings.TrimSpace(line[:at]))
	return key, strings.TrimSpace(line[at+1:]), key != ""
}

func isBlank(line string) bool { return strings.TrimSpace(line) == "" }

func isComment(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";")
}

func isBlankOrComment(line string) bool { return isBlank(line) || isComment(line) }

func indentation(line string) string { return line[:len(line)-len(strings.TrimLeft(line, " \t"))] }

func lineEnding(line string) string { return line[len(strings.TrimRight(line, "\r\n")):] }

func withEOL(line, eol string) string {
	if lineEnding(line) != "" {
		return line
	}
	return line + eol
}
