package cli

import (
	"slices"

	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/store"
)

func (a *App) sortCommand() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:   "sort",
		Short: "Put default first, then the other profiles in alphabetical order",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			v, err := a.load()
			if err != nil {
				return err
			}
			plan, err := edit.Sort(v.snapshot.Files())
			if err != nil {
				return err
			}
			if plan.Summary == "" {
				return a.nothingToDo("Already sorted.")
			}
			return a.carryOut(apply, v.snapshot, plan, store.Change{Files: plan.Files})
		},
	}
	addApplyFlag(cmd, &apply)
	return cmd
}

// place is where a section ends up. A diff of moved blocks is unreadable, so a
// change of order is shown as a list of these.
type place struct {
	Section string `json:"section"`
	Was     int    `json:"was"`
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
