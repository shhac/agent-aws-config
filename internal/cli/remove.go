package cli

import (
	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
)

func (a *App) removeCommand() *cobra.Command {
	var apply bool
	var options edit.RemoveOptions
	cmd := &cobra.Command{
		Use:               "rm <profile>",
		Short:             "Remove a profile",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeProfiles(),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.change(apply, "", func(v view) (edit.Plan, error) {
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
