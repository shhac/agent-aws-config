// Package ini reads and edits the AWS shared config format without disturbing
// anything it was not asked to change.
//
// A Document is its original lines, and an untouched one renders back byte for
// byte. Nothing is normalised: comments, spacing, nested settings and unknown
// sections all survive an edit elsewhere in the file.
package ini

import (
	"fmt"
	"slices"
	"strings"
)

// Document is one parsed file.
type Document struct {
	preamble []string
	sections []*Section
}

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

// Comments returns every comment line in the file, including any above the first
// section.
func (d *Document) Comments() []string {
	var out []string
	for _, line := range splitLines(d.String()) {
		if isComment(line) {
			out = append(out, strings.TrimRight(line, "\r\n"))
		}
	}
	return out
}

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
	} else if len(d.preamble) > 0 {
		d.preamble = separated(d.preamble, eol)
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
