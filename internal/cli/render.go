package cli

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	output "github.com/shhac/lib-agent-output"
)

// writeColumns prints rows with each column as wide as its widest cell.
func writeColumns(w io.Writer, rows [][]string) {
	var widths []int
	for _, row := range rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	for _, row := range rows {
		var line strings.Builder
		for i, cell := range row {
			line.WriteString(pad(cell, widths[i]+2))
		}
		_, _ = fmt.Fprintln(w, strings.TrimRight(line.String(), " "))
	}
}

func pad(text string, width int) string {
	return text + strings.Repeat(" ", max(0, width-utf8.RuneCountInString(text)))
}

func orDash(text string) string {
	if text == "" {
		return "-"
	}
	return text
}

const (
	red    = "31"
	green  = "32"
	yellow = "33"
)

func paint(w io.Writer, color, text string) string {
	if color == "" || !output.Enabled(w) {
		return text
	}
	return "\x1b[" + color + "m" + text + "\x1b[0m"
}
