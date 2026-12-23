// Package shell splits command lines and quoted section names into words, and
// remembers where each word sat so one can be replaced without reformatting the
// rest.
package shell

import (
	"slices"
	"strings"
)

// Word is one shell word. Start and End are its byte range in the original
// text, quotes included.
type Word struct {
	Text       string
	Start, End int
}

// Split breaks text into words the way a POSIX shell would, without expansion.
// ok is false when a quote is left open.
func Split(text string) (words []Word, ok bool) {
	var current strings.Builder
	start := -1
	quote := byte(0)
	begin := func(i int) {
		if start < 0 {
			start = i
		}
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case c == '\\' && quote != '\'' && i+1 < len(text):
			begin(i)
			i++
			current.WriteByte(text[i])
		case quote != 0:
			current.WriteByte(c)
		case c == '\'' || c == '"':
			begin(i)
			quote = c
		case strings.IndexByte(" \t\r\n", c) >= 0:
			if start >= 0 {
				words = append(words, Word{Text: current.String(), Start: start, End: i})
				current.Reset()
				start = -1
			}
		default:
			begin(i)
			current.WriteByte(c)
		}
	}
	if start >= 0 {
		words = append(words, Word{Text: current.String(), Start: start, End: len(text)})
	}
	return words, quote == 0
}

// Quote returns text as a single word, quoted only when it has to be.
func Quote(text string) string {
	if text != "" && !strings.ContainsAny(text, " \t\"'\\$`&|;<>()*?#~") {
		return text
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(text) + `"`
}

// Replacement is new text for the byte range of a Word.
type Replacement struct {
	Word Word
	Text string
}

// Replace swaps words in text, leaving everything between them alone.
func Replace(text string, replacements []Replacement) string {
	ordered := slices.Clone(replacements)
	slices.SortFunc(ordered, func(a, b Replacement) int { return b.Word.Start - a.Word.Start })
	for _, r := range ordered {
		text = text[:r.Word.Start] + r.Text + text[r.Word.End:]
	}
	return text
}
