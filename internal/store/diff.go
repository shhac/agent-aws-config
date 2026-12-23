package store

import (
	"slices"
	"strings"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/secret"
)

// DiffLine is one line of a change, with secrets already hidden. Mark is '+',
// '-', or ' ' for a section header shown only to say where a change is.
type DiffLine struct {
	Mark byte
	Text string
}

// Diff shows what an edit did to a document. after must have been edited from a
// document with the same text as before, because sections are matched by the
// line they started on. Profiles look so alike that matching them by content can
// credit a change to the wrong one.
//
// Unchanged settings are left out, and so are blank lines.
func Diff(before, after *ini.Document) []DiffLine {
	var out []DiffLine
	for _, g := range groupsOf(before, after) {
		out = append(out, g.lines()...)
	}
	return out
}

func groupsOf(before, after *ini.Document) []group {
	var groups []group
	remaining := before.Sections()
	for _, section := range after.Sections() {
		at := slices.IndexFunc(remaining, func(s *ini.Section) bool { return s.Line() == section.Line() })
		if at < 0 {
			groups = append(groups, whole('+', section))
			continue
		}
		for _, gone := range remaining[:at] {
			groups = append(groups, whole('-', gone))
		}
		groups = append(groups, within(remaining[at], section))
		remaining = remaining[at+1:]
	}
	for _, gone := range remaining {
		groups = append(groups, whole('-', gone))
	}
	dropKeptComments(groups, before, after)
	return groups
}

// dropKeptComments leaves out comments that are still in the file. A comment
// belongs to the section it sits below, so adding or removing a neighbour makes it
// look removed from one section and added to another.
func dropKeptComments(groups []group, before, after *ini.Document) {
	net := map[string]int{}
	for _, comment := range before.Comments() {
		net[comment]--
	}
	for _, comment := range after.Comments() {
		net[comment]++
	}
	for i := range groups {
		groups[i].changes = slices.DeleteFunc(groups[i].changes, func(c change) bool {
			left, isComment := net[c.raw]
			if !isComment {
				return false
			}
			if left*c.step() <= 0 {
				return true
			}
			net[c.raw] -= c.step()
			return false
		})
	}
}

// group is the changes to one section. where is its header, for when that isn't
// among them.
type group struct {
	where   string
	changes []change
}

type change struct {
	mark byte
	line
}

func (c change) step() int {
	if c.mark == '+' {
		return 1
	}
	return -1
}

func (g group) lines() []DiffLine {
	if len(g.changes) == 0 {
		return nil
	}
	var out []DiffLine
	if g.where != "" {
		out = append(out, DiffLine{' ', g.where})
	}
	for _, c := range g.changes {
		out = append(out, DiffLine{c.mark, c.shown})
	}
	return out
}

// line pairs the real text, which decides whether something changed, with the
// text that is safe to show.
type line struct{ raw, shown string }

func linesOf(s *ini.Section) []line {
	raw, shown := s.Lines(), secret.Section(s)
	out := make([]line, len(raw))
	for i := range raw {
		out[i] = line{raw[i], shown[i]}
	}
	return out
}

func whole(mark byte, s *ini.Section) group {
	var g group
	for _, l := range linesOf(s) {
		if strings.TrimSpace(l.raw) != "" {
			g.changes = append(g.changes, change{mark, l})
		}
	}
	return g
}

func within(before, after *ini.Section) group {
	a, b := linesOf(before), linesOf(after)
	changes := compare(a[1:], b[1:])
	if a[0].raw == b[0].raw {
		return group{where: a[0].shown, changes: changes}
	}
	return group{changes: append([]change{{'-', a[0]}, {'+', b[0]}}, changes...)}
}

// compare returns the added and removed lines, using their longest common
// subsequence.
func compare(a, b []line) []change {
	isBlank := func(l line) bool { return strings.TrimSpace(l.raw) == "" }
	a, b = slices.DeleteFunc(a, isBlank), slices.DeleteFunc(b, isBlank)
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i].raw == b[j].raw {
				common[i][j] = common[i+1][j+1] + 1
				continue
			}
			common[i][j] = max(common[i+1][j], common[i][j+1])
		}
	}
	var out []change
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i].raw == b[j].raw:
			i, j = i+1, j+1
		case j == len(b) || (i < len(a) && common[i+1][j] >= common[i][j+1]):
			out = append(out, change{'-', a[i]})
			i++
		default:
			out = append(out, change{'+', b[j]})
			j++
		}
	}
	return out
}
