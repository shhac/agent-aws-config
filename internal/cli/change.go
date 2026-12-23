package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
	"github.com/shhac/agent-aws-config/internal/profile"
	"github.com/shhac/agent-aws-config/internal/store"
)

const nothingWritten = "Nothing written. Run again with --apply to make this change."

func addApplyFlag(cmd *cobra.Command, apply *bool) {
	cmd.Flags().BoolVar(apply, "apply", false, "Make the change instead of previewing it")
}

// change plans an edit and then previews or applies it.
func (a *App) change(apply bool, plan func(view) (edit.Plan, error)) error {
	v, err := a.load()
	if err != nil {
		return err
	}
	p, err := plan(v)
	if err != nil {
		return err
	}
	return a.carryOut(apply, v.snapshot, p, store.Change{Files: p.Files})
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

func (a *App) carryOut(apply bool, snapshot store.Snapshot, plan edit.Plan, change store.Change) error {
	record := changeRecord{Applied: apply, Summary: plan.Summary, Files: a.fileChanges(snapshot, change), Notes: plan.Notes}
	if plan.Reordered {
		record.Files = a.orderChanges(snapshot, change)
	}
	if !apply {
		record.Hint = nothingWritten
		return a.printChange(record)
	}
	backup, err := a.Store.Apply(snapshot, change)
	if err != nil {
		return err
	}
	record.Summary, record.Backup = plan.Done, a.tilde(backup)
	return a.printChange(record)
}

func (a *App) fileChanges(snapshot store.Snapshot, change store.Change) []fileChange {
	before := snapshot.Files()
	var out []fileChange
	for _, file := range profile.BothFiles {
		old := snapshot.Get(file)
		c := fileChange{File: a.tilde(old.Path), lines: store.Diff(before.Get(file), change.Files.Get(file))}
		if slices.Contains(change.Private, file) {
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

func (a *App) orderChanges(snapshot store.Snapshot, change store.Change) []fileChange {
	before := snapshot.Files()
	var out []fileChange
	for _, file := range profile.BothFiles {
		old, updated := before.Get(file), change.Files.Get(file)
		if old.String() != updated.String() {
			out = append(out, fileChange{File: a.tilde(snapshot.Get(file).Path), Order: newOrder(old, updated)})
		}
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

func (a *App) renameCommand() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:               "rename <old> <new>",
		Short:             "Rename a profile and everything that refers to it",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: a.completeProfiles(),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.change(apply, func(v view) (edit.Plan, error) {
				return edit.Rename(v.snapshot.Files(), args[0], args[1])
			})
		},
	}
	addApplyFlag(cmd, &apply)
	return cmd
}

func (a *App) removeCommand() *cobra.Command {
	var apply bool
	var options edit.RemoveOptions
	cmd := &cobra.Command{
		Use:               "rm <profile>",
		Short:             "Remove a profile",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeProfiles(),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.change(apply, func(v view) (edit.Plan, error) {
				return edit.Remove(v.snapshot.Files(), args[0], options)
			})
		},
	}
	cmd.Flags().BoolVar(&options.Cascade, "cascade", false, "Also remove every profile that depends on it")
	cmd.Flags().StringVar(&options.Repoint, "repoint", "", "Move profiles that depend on it to this login")
	_ = cmd.RegisterFlagCompletionFunc("repoint", a.completeWith(profileNames))
	cmd.MarkFlagsMutuallyExclusive("cascade", "repoint")
	addApplyFlag(cmd, &apply)
	return cmd
}

func (a *App) loginCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "login", Short: "Manage the profiles that others get credentials from"}
	unknownSubcommand(cmd)
	var apply bool
	var serial, from string
	replace := &cobra.Command{
		Use:               "replace <login>",
		Short:             "Move a login and its dependents to a new MFA device",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeProfiles(),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.change(apply, func(v view) (edit.Plan, error) {
				return edit.ReplaceMFA(v.snapshot.Files(), args[0], serial, from)
			})
		},
	}
	replace.Flags().StringVar(&serial, "mfa-serial", "", "The new device's serial or ARN")
	replace.Flags().StringVar(&from, "from", "", "The device to replace, if more than one is in use")
	_ = replace.MarkFlagRequired("mfa-serial")
	addApplyFlag(replace, &apply)
	cmd.AddCommand(replace)
	return cmd
}
