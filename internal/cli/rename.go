package cli

import (
	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
)

func (a *App) renameCommand() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:               "rename <old> <new>",
		Short:             "Rename a profile and everything that refers to it",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: a.completeProfiles(),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.change(apply, "", func(v view) (edit.Plan, error) {
				return edit.Rename(v.snapshot.Files(), args[0], args[1])
			})
		},
	}
	addApplyFlag(cmd, &apply)
	return cmd
}
