package cli

import (
	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
)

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
			return a.change(apply, "", func(v view) (edit.Plan, error) {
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
