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
	remaining := before.Sections()
	for _, section := range after.Sections() {
		at := slices.IndexFunc(remaining, func(s *ini.Section) bool { return s.Line() == section.Line() })
		if at < 0 {
			out = append(out, whole('+', section)...)
			continue
		}
		for _, gone := range remaining[:at] {
			out = append(out, whole('-', gone)...)
		}
		out = append(out, within(remaining[at], section)...)
		remaining = remaining[at+1:]
	}
	for _, gone := range remaining {
		out = append(out, whole('-', gone)...)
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

func whole(mark byte, s *ini.Section) []DiffLine {
	var out []DiffLine
	for _, l := range linesOf(s) {
		if strings.TrimSpace(l.raw) != "" {
			out = append(out, DiffLine{mark, l.shown})
		}
	}
	return out
}

func within(before, after *ini.Section) []DiffLine {
	a, b := linesOf(before), linesOf(after)
	var out []DiffLine
	if a[0].raw != b[0].raw {
		out = []DiffLine{{'-', a[0].shown}, {'+', b[0].shown}}
	}
	for _, change := range compare(a[1:], b[1:]) {
		if len(out) == 0 {
			out = append(out, DiffLine{' ', a[0].shown})
		}
		out = append(out, change)
	}
	return out
}

// compare returns the added and removed lines, using their longest common
// subsequence.
func compare(a, b []line) []DiffLine {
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
	var out []DiffLine
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i].raw == b[j].raw:
			i, j = i+1, j+1
		case j == len(b) || (i < len(a) && common[i+1][j] >= common[i][j+1]):
			out = append(out, DiffLine{'-', a[i].shown})
			i++
		default:
			out = append(out, DiffLine{'+', b[j].shown})
			j++
		}
	}
	return out
}
