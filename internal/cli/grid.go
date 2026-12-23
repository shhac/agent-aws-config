package cli

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
	"github.com/shhac/agent-aws-config/internal/profile"
)

type gridRow struct {
	role  string
	cells map[string][]string
}

type gridGroup struct {
	login string
	rows  []*gridRow
}

// gridGroups arranges role profiles by login, then role, then account ID, each
// in the order the files first mention it.
func gridGroups(profiles []*profile.Profile) []*gridGroup {
	var groups []*gridGroup
	for _, p := range profiles {
		role, ok := p.Role()
		if !ok {
			continue
		}
		login := p.Login()
		if login == "" {
			login = "(" + string(p.Source()) + ")"
		}
		g := findOrAdd(&groups, func(g *gridGroup) bool { return g.login == login }, &gridGroup{login: login})
		row := findOrAdd(&g.rows, func(r *gridRow) bool { return r.role == role.Name() }, &gridRow{role: role.Name(), cells: map[string][]string{}})
		row.cells[role.AccountID] = append(row.cells[role.AccountID], p.Name)
	}
	return groups
}

func findOrAdd[T any](items *[]*T, matches func(*T) bool, fresh *T) *T {
	if i := slices.IndexFunc(*items, matches); i >= 0 {
		return (*items)[i]
	}
	*items = append(*items, fresh)
	return fresh
}

type gridRecord struct {
	Login     string   `json:"login"`
	Role      string   `json:"role"`
	Account   string   `json:"account"`
	AccountID string   `json:"account_id"`
	Profiles  []string `json:"profiles"`
}

func (a *App) gridCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "grid",
		Short: "Show which account and role combinations have a profile",
		Args:  cobra.NoArgs,
	}
	// Accounts are filtered apart from the rows, so that a role with no profile in
	// the chosen account still shows up as a gap.
	rows, columns := a.addFilter(cmd, byLogin, byRole), a.addFilter(cmd, byAccount)
	cmd.RunE = func(*cobra.Command, []string) error {
		v, err := a.load()
		if err != nil {
			return err
		}
		if err := slices.Concat(rows, columns).check(v.records()); err != nil {
			return err
		}
		groups := gridGroups(slices.DeleteFunc(v.set.All(), func(p *profile.Profile) bool { return !rows.matches(v.record(p)) }))
		accounts := slices.DeleteFunc(v.accounts, func(x profile.Account) bool {
			return !columns.matches(profileRecord{Account: x.Name, AccountID: x.ID})
		})
		if a.table() {
			a.printGrid(accounts, groups)
			return nil
		}
		return a.printRecords(gridRecords(accounts, groups))
	}
	cmd.AddCommand(a.gridAddCommand())
	return cmd
}

func gridRecords(accounts []profile.Account, groups []*gridGroup) []any {
	records := []any{}
	for _, g := range groups {
		for _, row := range g.rows {
			for _, account := range accounts {
				records = append(records, gridRecord{g.login, row.role, account.Name, account.ID, append([]string{}, row.cells[account.ID]...)})
			}
		}
	}
	return records
}

func (a *App) printGrid(accounts []profile.Account, groups []*gridGroup) {
	if len(groups) == 0 {
		_, _ = fmt.Fprintln(a.Out, "No profiles with a role.")
		return
	}
	const indent, gap = 2, 2
	label := 0
	for _, g := range groups {
		for _, row := range g.rows {
			label = max(label, indent+utf8.RuneCountInString(row.role)+gap)
		}
	}
	header := strings.Repeat(" ", label)
	for _, account := range accounts {
		header += pad(account.Name, utf8.RuneCountInString(account.Name)+gap)
	}
	_, _ = fmt.Fprintln(a.Out, strings.TrimRight(header, " "))
	for _, g := range groups {
		_, _ = fmt.Fprintln(a.Out, g.login)
		for _, row := range g.rows {
			line := pad(strings.Repeat(" ", indent)+row.role, label)
			for _, account := range accounts {
				mark := "·"
				if len(row.cells[account.ID]) > 0 {
					mark = "✓"
				}
				width := utf8.RuneCountInString(account.Name)
				line += pad(strings.Repeat(" ", (width-1)/2)+mark, width+gap)
			}
			_, _ = fmt.Fprintln(a.Out, strings.TrimRight(line, " "))
		}
	}
}

func (a *App) gridAddCommand() *cobra.Command {
	var request edit.AddRoleRequest
	var apply bool
	cmd := &cobra.Command{
		Use:     "add",
		Short:   "Add a role in one or more accounts",
		Args:    cobra.NoArgs,
		Example: "  agent-aws-config grid add --role ReadOnlyRole --account dev,prod --login acme",
		RunE: func(*cobra.Command, []string) error {
			return a.change(apply, "", func(v view) (edit.Plan, error) {
				return edit.AddRole(v.snapshot.Files(), v.chosen, request)
			})
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&request.Role, "role", "", "Role to add")
	flags.StringSliceVar(&request.Accounts, "account", nil, "Accounts to add it in, by name or ID (comma-separated)")
	flags.StringVar(&request.Login, "login", "", "Profile to get credentials from")
	flags.StringVar(&request.Name, "name", "", "Pattern for new names, using {account}, {role} and {login}")
	flags.StringVar(&request.Region, "region", "", "Region (default: the one similar profiles use)")
	addApplyFlag(cmd, &apply)
	a.completeFlag(cmd, "role", byRole)
	a.completeFlag(cmd, "account", byAccount)
	a.completeFlag(cmd, "login", byLogin)
	a.completeFlag(cmd, "region", byRegion)
	for _, name := range []string{"role", "account", "login"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}
