package cli

import (
	"context"

	output "github.com/shhac/lib-agent-output"
	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
	"github.com/shhac/agent-aws-config/internal/store"
)

func (a *App) keysCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "keys", Short: "Manage plaintext keys"}
	unknownSubcommand(cmd)
	var apply, replace bool
	move := &cobra.Command{
		Use:               "import <login>",
		Short:             "Move a login's plaintext keys into aws-vault",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeProfiles(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.importKeys(cmd.Context(), args[0], apply, replace)
		},
	}
	move.Flags().BoolVar(&replace, "replace", false, "Replace different keys already in aws-vault, keeping a copy of them there")
	addApplyFlag(move, &apply)
	cmd.AddCommand(move)
	return cmd
}

func (a *App) importKeys(ctx context.Context, login string, apply, replace bool) error {
	v, err := a.load()
	if err != nil {
		return err
	}
	plan, keys, err := edit.ImportKeys(v.snapshot.Files(), login)
	if err != nil {
		return err
	}
	if apply {
		if err := a.Store.Ready(); err != nil {
			return err
		}
		note, err := a.storeKeys(ctx, login, keys, replace)
		if err != nil {
			return err
		}
		if note != "" {
			plan.Notes = append(plan.Notes, note)
		}
	}
	return a.carryOut(apply, v.snapshot, plan, store.Change{Files: plan.Files, Forget: []string{keys.Secret}})
}

// storeKeys puts the keys in aws-vault before anything is removed from the
// files. What was there before may be the only copy of a live key, so it is
// never overwritten without being kept.
func (a *App) storeKeys(ctx context.Context, login string, keys edit.Keys, replace bool) (note string, err error) {
	exists, err := a.Vault.Has(ctx, login)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", a.Vault.Store(ctx, login, keys)
	}
	stored, err := a.Vault.Read(ctx, login)
	if err != nil {
		return "", err
	}
	if stored == keys {
		return "aws-vault already held these keys", nil
	}
	if !replace {
		return "", output.Newf(output.FixableByHuman, "aws-vault already has different keys for %s: %s there, %s in the file", login, keyEnding(stored), keyEnding(keys)).
			WithHint("check which is current in the AWS console; --replace uses the file's and keeps the others under a new name")
	}
	kept := login + "-replaced-" + a.Store.Now().UTC().Format("20060102T150405Z")
	if err := a.Vault.Store(ctx, kept, stored); err != nil {
		return "", err
	}
	return "the keys aws-vault had before are now stored there as " + kept, a.Vault.Store(ctx, login, keys)
}

func keyEnding(k edit.Keys) string {
	return "one ending " + k.ID[max(0, len(k.ID)-4):]
}
