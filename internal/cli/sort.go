package cli

import (
	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
)

func (a *App) sortCommand() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:   "sort",
		Short: "Put default first, then the other profiles in alphabetical order",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return a.change(apply, "Already sorted.", func(v view) (edit.Plan, error) { return edit.Sort(v.snapshot.Files()) })
		},
	}
	addApplyFlag(cmd, &apply)
	return cmd
}
