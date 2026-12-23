package ini

import (
	"regexp"
	"slices"
	"strings"
)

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
