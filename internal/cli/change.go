package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
	"github.com/shhac/agent-aws-config/internal/store"
)

const nothingWritten = "Nothing written. Run again with --apply to make this change."

func addApplyFlag(cmd *cobra.Command, apply *bool) {
	cmd.Flags().BoolVar(apply, "apply", false, "Make the change instead of previewing it")
}

// change plans an edit and then previews or applies it. idle is what to say when
// there is nothing to do.
func (a *App) change(apply bool, idle string, plan func(view) (edit.Plan, error)) error {
	v, err := a.load()
	if err != nil {
		return err
	}
	p, err := plan(v)
	if err != nil {
		return err
	}
	if p.Summary == "" {
		return a.nothingToDo(idle)
	}
	return a.carryOut(apply, v.snapshot, p)
}

type fileChange struct {
	File string `json:"file"`
	Diff string `json:"diff,omitempty"`
	Mode string `json:"mode,omitempty"`
	// Order lists the sections as they will be, if they move.
	Order []place `json:"order,omitempty"`

	lines []store.DiffLine
}

type changeRecord struct {
	Applied bool         `json:"applied"`
	Summary string       `json:"summary"`
	Files   []fileChange `json:"files"`
	Notes   []string     `json:"notes,omitempty"`
	Backup  string       `json:"backup,omitempty"`
	Hint    string       `json:"hint,omitempty"`
}

func (a *App) carryOut(apply bool, snapshot store.Snapshot, plan edit.Plan, forget ...string) error {
	record := changeRecord{Applied: apply, Summary: plan.Summary, Files: a.fileChanges(snapshot, plan), Notes: plan.Notes}
	if !apply {
		record.Hint = nothingWritten
		return a.printChange(record)
	}
	backup, err := a.Store.Apply(snapshot, store.Change{Files: plan.Files, Private: plan.Private, Forget: forget})
	if err != nil {
		return err
	}
	record.Summary, record.Backup = plan.Done, a.tilde(backup)
	return a.printChange(record)
}

func (a *App) fileChanges(snapshot store.Snapshot, plan edit.Plan) []fileChange {
	before := snapshot.Files()
	var out []fileChange
	for _, file := range profile.BothFiles {
		old, updated := snapshot.Get(file), plan.Files.Get(file)
		if moved(updated) {
			out = append(out, fileChange{File: a.tilde(old.Path), Order: newOrder(before.Get(file), updated)})
			continue
		}
		c := fileChange{File: a.tilde(old.Path), lines: store.Diff(before.Get(file), updated)}
		if slices.Contains(plan.Private, file) {
			c.Mode = fmt.Sprintf("%04o → 0600", old.Mode)
		}
		if len(c.lines) == 0 && c.Mode == "" {
			continue
		}
		var text []string
		for _, line := range c.lines {
			text = append(text, string(line.Mark)+" "+line.Text)
		}
		c.Diff = strings.Join(text, "\n")
		out = append(out, c)
	}
	return out
}

func (a *App) printChange(r changeRecord) error {
	if !a.table() {
		return a.printRecord(r)
	}
	if !r.Applied {
		a.printDiff(r.Files)
	}
	_, _ = fmt.Fprintln(a.Out, r.Summary)
	for _, note := range r.Notes {
		_, _ = fmt.Fprintln(a.Out, paint(a.Out, yellow, "note:"), note)
	}
	if r.Applied {
		_, _ = fmt.Fprintln(a.Out, "backup:", r.Backup)
		return nil
	}
	_, _ = fmt.Fprintln(a.Out, r.Hint)
	return nil
}

func (a *App) printDiff(files []fileChange) {
	colors := map[byte]string{'+': green, '-': red}
	for _, f := range files {
		_, _ = fmt.Fprintln(a.Out, f.File)
		if f.Mode != "" {
			_, _ = fmt.Fprintln(a.Out, "  mode", f.Mode)
		}
		for _, line := range f.lines {
			_, _ = fmt.Fprintln(a.Out, paint(a.Out, colors[line.Mark], string(line.Mark)+" "+line.Text))
		}
		a.printOrder(f.Order)
		_, _ = fmt.Fprintln(a.Out)
	}
}

func (a *App) printOrder(order []place) {
	var rows [][]string
	for i, p := range order {
		was := ""
		if p.Was != i+1 {
			was = fmt.Sprintf("was %d", p.Was)
		}
		rows = append(rows, []string{fmt.Sprintf("%4d", i+1), "[" + p.Section + "]", was})
	}
	writeColumns(a.Out, rows)
}

// place is where a section ends up. A diff of moved blocks is unreadable, so a
// change of order is shown as a list of these.
type place struct {
	Section string `json:"section"`
	Was     int    `json:"was"`
}

// moved reports whether any section changed places with another. Only sorting does
// that, and it changes nothing else, so the new order is the whole change. Added
// sections have no line of their own.
func moved(after *ini.Document) bool {
	kept := slices.DeleteFunc(after.Sections(), func(s *ini.Section) bool { return s.Line() == 0 })
	return !slices.IsSortedFunc(kept, func(a, b *ini.Section) int { return a.Line() - b.Line() })
}

func newOrder(before, after *ini.Document) []place {
	old := before.Sections()
	var out []place
	for _, s := range after.Sections() {
		was := slices.IndexFunc(old, func(o *ini.Section) bool { return o.Line() == s.Line() })
		out = append(out, place{Section: s.Name(), Was: was + 1})
	}
	return out
}

func (a *App) nothingToDo(message string) error {
	if !a.table() {
		return a.printRecord(changeRecord{Summary: message, Files: []fileChange{}})
	}
	_, _ = fmt.Fprintln(a.Out, message)
	return nil
}
