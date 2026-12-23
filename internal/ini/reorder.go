package ini

import "slices"

// Reorder rearranges the sections into the given order, which must hold every
// section once. Comments touching a header move with it, and the blank lines
// between sections stay where they are. It returns how many sections took along a
// comment that stands apart from any header, since that might have been a heading
// for the sections below it.
func (d *Document) Reorder(order []*Section) (loose int) {
	above, gaps := d.detach()
	eol, end := d.eol(), len(order)-1
	d.preamble = append(d.preamble, above[order[0]]...)
	for i, s := range order {
		if len(s.trailingComments()) > 0 {
			loose++
		}
		touches := len(s.body) > 0 && isComment(s.body[len(s.body)-1])
		if touches && len(gaps[i]) == 0 && i < end {
			gaps[i] = []string{eol}
		}
		s.body = append(s.body, gaps[i]...)
		if i < end {
			s.body = append(s.body, above[order[i+1]]...)
		}
	}
	d.sections = slices.Clone(order)
	return loose
}

// detach takes the sections apart: the comments above each header, and the blank
// lines after each section. The last line gets a line ending, as it may not stay
// last.
func (d *Document) detach() (above map[*Section][]string, gaps [][]string) {
	above, gaps = map[*Section][]string{}, make([][]string, len(d.sections))
	d.preamble, above[d.sections[0]] = splitTouchingComments(d.preamble)
	for i, s := range d.sections {
		if i+1 < len(d.sections) {
			s.body, above[d.sections[i+1]] = splitTouchingComments(s.body)
		}
		s.body, gaps[i] = splitTrailingBlanks(s.body)
	}
	last, eol := d.sections[len(d.sections)-1], d.eol()
	last.header = withEOL(last.header, eol)
	if n := len(last.body); n > 0 {
		last.body[n-1] = withEOL(last.body[n-1], eol)
	}
	return above, gaps
}

// splitTouchingComments separates the comments directly above whatever follows.
func splitTouchingComments(lines []string) (rest, comments []string) {
	return splitEnd(lines, isComment)
}

func splitTrailingBlanks(lines []string) (rest, blanks []string) { return splitEnd(lines, isBlank) }

func splitEnd(lines []string, matches func(string) bool) (rest, end []string) {
	start := len(lines)
	for start > 0 && matches(lines[start-1]) {
		start--
	}
	return slices.Clone(lines[:start]), slices.Clone(lines[start:])
}
