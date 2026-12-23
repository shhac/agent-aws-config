package cli

import (
	"fmt"
	"slices"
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
			name := strings.Join(args[1:], "")
			return a.nameAccount(args[0], name)
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "Go back to the name inferred from profile names")
	return cmd
}

func (a *App) nameAccount(account, name string) error {
	v, err := a.load()
	if err != nil {
		return err
	}
	id := account
	if i := slices.IndexFunc(v.accounts, func(x profile.Account) bool { return x.Name == account }); i >= 0 {
		id = v.accounts[i].ID
	}
	if !profile.IsAccountID(id) {
		return output.Newf(output.FixableByAgent, "no account named %s", account).WithHint("list them with 'agent-aws-config accounts'")
	}
	if strings.ContainsAny(name, ", \t\r\n") {
		return output.New("an account name can't contain spaces or commas", output.FixableByAgent)
	}
	if slices.ContainsFunc(v.accounts, func(x profile.Account) bool { return x.ID != id && x.Name == name }) {
		return output.Newf(output.FixableByAgent, "another account is already called %s", name)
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
