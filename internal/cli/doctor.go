package cli

import (
	"fmt"
	"strings"

	output "github.com/shhac/lib-agent-output"
	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/doctor"
	"github.com/shhac/agent-aws-config/internal/edit"
	"github.com/shhac/agent-aws-config/internal/profile"
	"github.com/shhac/agent-aws-config/internal/store"
)

func (a *App) doctorCommand() *cobra.Command {
	var fix, apply bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Find problems in the AWS files, and fix the safe ones",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if apply && !fix {
				return output.New("--apply needs --fix", output.FixableByAgent)
			}
			if fix {
				return a.fix(apply)
			}
			return a.diagnose()
		},
	}
	cmd.Flags().BoolVar(&fix, "fix", false, "Preview fixes that don't change how any profile behaves")
	addApplyFlag(cmd, &apply)
	return cmd
}

func (a *App) diagnose() error {
	v, err := a.load()
	if err != nil {
		return err
	}
	interrupted, err := a.Store.Interrupted()
	if err != nil {
		return err
	}
	findings := doctor.Check(v.snapshot, interrupted)
	if a.table() {
		a.printFindings(findings)
	} else if err := a.printFindingRecords(findings); err != nil {
		return err
	}
	if len(findings) > 0 && findings[0].Level == doctor.Error {
		return errFindings
	}
	return nil
}

func (a *App) printFindingRecords(findings []doctor.Finding) error {
	records := []any{}
	for _, f := range findings {
		records = append(records, f)
	}
	return a.printRecords(records)
}

func (a *App) printFindings(findings []doctor.Finding) {
	if len(findings) == 0 {
		_, _ = fmt.Fprintln(a.Out, "No problems found.")
		return
	}
	var rows [][]string
	counts := map[doctor.Level]int{}
	fixable := false
	for _, f := range findings {
		counts[f.Level]++
		fixable = fixable || f.Fixable
		advice := f.Hint
		if f.Fixable {
			advice = "fixable"
		}
		rows = append(rows, []string{string(f.Level), f.Message, advice})
	}
	writeColumns(a.Out, rows)
	var totals []string
	for _, t := range []struct {
		level doctor.Level
		noun  string
	}{{doctor.Error, "error"}, {doctor.Warn, "warning"}, {doctor.Info, "note"}} {
		if n := counts[t.level]; n > 0 {
			totals = append(totals, plural(n, t.noun))
		}
	}
	summary := "\n" + strings.Join(totals, ", ") + "."
	if fixable {
		summary += " Preview fixes with: " + appName + " doctor --fix"
	}
	_, _ = fmt.Fprintln(a.Out, summary)
}

func (a *App) fix(apply bool) error {
	v, err := a.load()
	if err != nil {
		return err
	}
	plan, private, err := planFix(v.snapshot)
	if err != nil {
		return err
	}
	if plan.Summary == "" {
		return a.nothingToFix()
	}
	return a.carryOut(apply, v.snapshot, plan, store.Change{Files: plan.Files, Private: private})
}

// planFix also lists the files to make private. That goes by what they will
// hold, since tidying can move a secret from one to the other.
func planFix(snapshot store.Snapshot) (edit.Plan, []profile.File, error) {
	plan, err := edit.Consolidate(snapshot.Files())
	if err != nil {
		if len(doctor.Exposed(snapshot, snapshot.Files())) == 0 {
			return edit.Plan{}, nil, err
		}
		// A file too broken to edit can still be made private.
		plan = edit.Plan{Files: snapshot.Files(), Notes: []string{"nothing else can be tidied yet: " + err.Error()}}
	}
	private := doctor.Exposed(snapshot, plan.Files)
	plan.Summary = joinSentences(privacy("to make private", private), plan.Summary)
	plan.Done = joinSentences(privacy("made private", private), plan.Done)
	return plan, private, nil
}

func (a *App) nothingToFix() error {
	const message = "Nothing to fix."
	if !a.table() {
		return a.printRecord(changeRecord{Summary: message, Files: []fileChange{}})
	}
	_, _ = fmt.Fprintln(a.Out, message)
	return nil
}

func privacy(what string, files []profile.File) string {
	if len(files) == 0 {
		return ""
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = string(f)
	}
	return plural(len(files), "file") + " " + what + ": " + strings.Join(names, ", ")
}

func joinSentences(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "; ")
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
