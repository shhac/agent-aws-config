package ini

import "slices"

// Reorder rearranges the sections into the given order, which must hold every
// section once. Comments touching a header move with it, and the blank lines
// between sections stay where they are. It returns how many sections took along a
// comment that stands apart from any header, since that might have been a heading
// for the sections below it.
func (d *Document) Reorder(order []*Section) (loose int) {
	eol := d.eol()
	above := map[*Section][]string{}
	gaps := make([][]string, len(d.sections))
	previous := &d.preamble
	for i, s := range d.sections {
		*previous, above[s] = splitTouchingComments(*previous)
		if i > 0 {
			d.sections[i-1].body, gaps[i-1] = splitTrailingBlanks(*previous)
		}
		previous = &s.body
	}
	end := len(d.sections) - 1
	last := d.sections[end]
	last.header = withEOL(last.header, eol)
	last.body, gaps[end] = splitTrailingBlanks(last.body)
	if n := len(last.body); n > 0 {
		last.body[n-1] = withEOL(last.body[n-1], eol)
	}

	previous = &d.preamble
	for i, s := range order {
		*previous = append(*previous, above[s]...)
		if len(s.trailingComments()) > 0 {
			loose++
		}
		touches := len(s.body) > 0 && isComment(s.body[len(s.body)-1])
		if touches && len(gaps[i]) == 0 && i < end {
			gaps[i] = []string{eol}
		}
		s.body = append(s.body, gaps[i]...)
		previous = &s.body
	}
	d.sections = slices.Clone(order)
	return loose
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
