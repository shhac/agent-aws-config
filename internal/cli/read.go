package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
	"github.com/shhac/agent-aws-config/internal/profile"
	"github.com/shhac/agent-aws-config/internal/secret"
)

type profileRecord struct {
	Profile       string `json:"profile"`
	Account       string `json:"account,omitempty"`
	AccountID     string `json:"account_id,omitempty"`
	Role          string `json:"role,omitempty"`
	Credentials   string `json:"credentials"`
	SourceProfile string `json:"source_profile,omitempty"`
	MFASerial     string `json:"mfa_serial,omitempty"`
	Region        string `json:"region,omitempty"`
}

func (v view) record(p *profile.Profile) profileRecord {
	r := profileRecord{
		Profile:       p.Name,
		Credentials:   string(p.Source()),
		SourceProfile: p.Login(),
		MFASerial:     p.Get(profile.MFASerial),
		Region:        p.Get(profile.Region),
	}
	if role, ok := p.Role(); ok {
		r.Account, r.AccountID, r.Role = v.accountName(role.AccountID), role.AccountID, role.Name()
	}
	return r
}

func (r profileRecord) row() []string {
	credentials := r.Credentials
	if r.SourceProfile != "" {
		credentials = "via " + r.SourceProfile
	}
	mfa := "-"
	if r.MFASerial != "" {
		mfa = "yes"
	}
	return []string{r.Profile, orDash(r.Account), orDash(r.Role), credentials, mfa, orDash(r.Region)}
}

func (a *App) listCommand() *cobra.Command {
	var login, account, role string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List profiles",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			v, err := a.load()
			if err != nil {
				return err
			}
			rows := [][]string{{"PROFILE", "ACCOUNT", "ROLE", "CREDENTIALS", "MFA", "REGION"}}
			records := []any{}
			for _, p := range v.set.All() {
				r := v.record(p)
				if (login != "" && r.SourceProfile != login) || (role != "" && r.Role != role) ||
					(account != "" && r.Account != account && r.AccountID != account) {
					continue
				}
				rows = append(rows, r.row())
				records = append(records, r)
			}
			if !a.table() {
				return a.printRecords(records)
			}
			if len(records) == 0 {
				_, _ = fmt.Fprintln(a.Out, "No matching profiles.")
				return nil
			}
			writeColumns(a.Out, rows)
			return nil
		},
	}
	cmd.Flags().StringVar(&login, "login", "", "Only profiles that get their credentials from this one")
	cmd.Flags().StringVar(&account, "account", "", "Only profiles in this account (name or ID)")
	cmd.Flags().StringVar(&role, "role", "", "Only profiles using this role")
	return cmd
}

type settingRecord struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	From  string `json:"from"`
	// Overrides is the losing value when the files disagree.
	Overrides string `json:"overrides,omitempty"`
	Repeated  bool   `json:"repeated,omitempty"`
}

type showRecord struct {
	Profile  string          `json:"profile"`
	Settings []settingRecord `json:"settings"`
	Chain    string          `json:"chain"`
	UsedBy   []string        `json:"used_by"`
}

func (a *App) showCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "show <profile>",
		Short:             "Show a profile's effective settings and where they come from",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeProfiles,
		RunE: func(_ *cobra.Command, args []string) error {
			v, err := a.load()
			if err != nil {
				return err
			}
			p := v.set.Get(args[0])
			if p == nil {
				return edit.NotFound(v.set, args[0])
			}
			r := showRecord{Profile: p.Name, Chain: v.describeChain(p), UsedBy: profile.Names(v.set.Users(p.Name))}
			for _, value := range p.Values() {
				r.Settings = append(r.Settings, describeSetting(value))
			}
			if !a.table() {
				return a.printRecord(r)
			}
			a.printShow(r)
			return nil
		},
	}
}

func describeSetting(v profile.Value) settingRecord {
	r := settingRecord{Key: v.Key, Value: secret.Value(v.Key, v.Text()), From: string(v.From)}
	if v.Other == nil {
		return r
	}
	if v.Other.Text() == v.Text() {
		r.Repeated = true
		return r
	}
	r.Overrides = secret.Value(v.Key, v.Other.Text())
	return r
}

func (a *App) printShow(r showRecord) {
	var rows [][]string
	for _, s := range r.Settings {
		from := s.From
		if s.Repeated {
			from += " (also in config, same)"
		}
		if s.Overrides != "" {
			from += " (config says " + oneLine(s.Overrides) + ")"
		}
		rows = append(rows, []string{s.Key, oneLine(s.Value), from})
	}
	writeColumns(a.Out, rows)
	usedBy := "nothing"
	if len(r.UsedBy) > 0 {
		usedBy = strings.Join(r.UsedBy, ", ")
	}
	_, _ = fmt.Fprintf(a.Out, "\nchain    %s\nused by  %s\n", r.Chain, usedBy)
}

func oneLine(text string) string {
	return strings.TrimPrefix(strings.ReplaceAll(text, "\n", ", "), ", ")
}

// describeChain tells the story from the login to the profile.
func (v view) describeChain(p *profile.Profile) string {
	chain := v.set.Chain(p)
	last := chain.Profiles[len(chain.Profiles)-1]
	var steps []string
	switch {
	case chain.Missing != "":
		steps = append(steps, chain.Missing+" (missing)")
	case chain.Loops:
		steps = append(steps, last.Login()+" (loop)")
	case last.Has(profile.RoleARN) && last.Source() != profile.FromProfile:
		steps = append(steps, string(last.Source()))
	case last.Has(profile.RoleARN):
		steps = append(steps, last.Name+" ("+string(profile.FromKeys)+")")
	default:
		steps = append(steps, last.Name+" ("+string(last.Source())+")")
	}
	for _, hop := range slices.Backward(chain.Profiles) {
		role, ok := hop.Role()
		if !ok {
			continue
		}
		if hop.Has(profile.MFASerial) {
			steps = append(steps, "MFA")
		}
		steps = append(steps, role.Name()+" in "+v.accountName(role.AccountID))
	}
	return strings.Join(steps, " → ")
}
