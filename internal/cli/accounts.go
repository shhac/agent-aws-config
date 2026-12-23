package cli

import (
	"fmt"
	"strings"

	output "github.com/shhac/lib-agent-output"
	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/profile"
)

type accountRecord struct {
	AccountID string   `json:"account_id"`
	Name      string   `json:"name"`
	From      string   `json:"from"`
	Profiles  []string `json:"profiles"`
}

func (a *App) accountsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "accounts",
		Short: "List account names, or choose one",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			v, err := a.load()
			if err != nil {
				return err
			}
			rows := [][]string{{"ACCOUNT", "NAME", "FROM", "PROFILES"}}
			records := []any{}
			for _, account := range v.accounts {
				from := "profile names"
				if account.Chosen {
					from = "your choice"
				} else if account.Name == account.ID {
					from = "no shared word"
				}
				rows = append(rows, []string{account.ID, account.Name, from, fmt.Sprint(len(account.Profiles))})
				records = append(records, accountRecord{account.ID, account.Name, from, profile.Names(account.Profiles)})
			}
			if !a.table() {
				return a.printRecords(records)
			}
			writeColumns(a.Out, rows)
			return nil
		},
	}
	cmd.AddCommand(a.accountsNameCommand())
	return cmd
}

func (a *App) accountsNameCommand() *cobra.Command {
	var clear bool
	cmd := &cobra.Command{
		Use:               "name <account> [<name>]",
		Short:             "Choose an account's name",
		Args:              cobra.RangeArgs(1, 2),
		ValidArgsFunction: a.completeAccounts(),
		RunE: func(_ *cobra.Command, args []string) error {
			if clear == (len(args) == 2) {
				return output.New("give either a name or --clear", output.FixableByAgent)
			}
			if clear {
				return a.nameAccount(args[0], "")
			}
			if args[1] == "" {
				return output.New("the name is empty; use --clear to go back to the inferred one", output.FixableByAgent)
			}
			return a.nameAccount(args[0], args[1])
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "Go back to the name inferred from profile names")
	return cmd
}

// nameAccount saves a name, or forgets the saved one when name is empty.
func (a *App) nameAccount(account, name string) error {
	v, err := a.load()
	if err != nil {
		return err
	}
	id, err := accountToName(v, account, name)
	if err != nil {
		return err
	}
	if err := a.Settings.NameAccount(id, name); err != nil {
		return err
	}
	if v, err = a.load(); err != nil {
		return err
	}
	if !a.table() {
		return a.printRecord(map[string]string{"account_id": id, "name": v.accountName(id)})
	}
	_, _ = fmt.Fprintf(a.Out, "%s is now called %s\n", id, v.accountName(id))
	return nil
}

// accountToName finds the account to rename, and refuses a name that would make it
// unclear which account was meant.
func accountToName(v view, account, name string) (string, error) {
	id := v.accountID(account)
	if !profile.IsAccountID(id) {
		return "", output.Newf(output.FixableByAgent, "no account named %s", account).WithHint("list them with 'agent-aws-config accounts'")
	}
	if strings.ContainsAny(name, ", \t\r\n") {
		return "", output.New("an account name can't contain spaces or commas", output.FixableByAgent)
	}
	if profile.IsAccountID(name) {
		return "", output.New("an account name can't look like an account ID", output.FixableByAgent)
	}
	if other := v.accountID(name); name != "" && other != name && other != id {
		return "", output.Newf(output.FixableByAgent, "another account is already called %s", name)
	}
	return id, nil
}
