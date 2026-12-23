package edit

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
)

// AddRoleRequest asks for one role in several accounts, through one login.
type AddRoleRequest struct {
	Role     string
	Accounts []string
	Login    string
	// Name is a pattern with {account}, {role} and {login}. Empty means copy the
	// naming of a matching profile in another account.
	Name   string
	Region string
}

// AddRole adds a profile for each account that doesn't have one yet.
func AddRole(files profile.Files, chosen map[string]string, request AddRoleRequest) (Plan, error) {
	set, login, err := openFor(files, request.Login)
	if err != nil {
		return Plan{}, err
	}
	accounts, err := pickAccounts(set.Accounts(chosen), chosen, request.Accounts)
	if err != nil {
		return Plan{}, err
	}
	serial := mfaFor(set, login)
	after := lastUsing(set, login)
	var added, skipped []string
	for _, account := range accounts {
		role := profile.Role{
			Partition: partitionFor(set, login.Name, account.ID),
			AccountID: account.ID,
			Path:      rolePath(set, login.Name, request.Role),
		}
		if existing := findRole(set, login.Name, role); existing != nil {
			skipped = append(skipped, fmt.Sprintf("%s already covers %s", existing.Name, account.Name))
			continue
		}
		name, err := newName(set, account, role, request)
		if err != nil {
			return Plan{}, err
		}
		after = addSection(set.Files.Config, after, profile.Header(profile.Config, name))
		if region := regionFor(set, login, account.ID, request.Region); region != "" {
			after.Set(profile.Region, region)
		}
		after.Set(profile.RoleARN, role.ARN())
		after.Set(profile.SourceProfile, login.Name)
		if serial != "" {
			after.Set(profile.MFASerial, serial)
		}
		added = append(added, name)
		set = profile.NewSet(set.Files)
	}
	if len(added) == 0 {
		return Plan{}, agentError("nothing to add: %s", strings.Join(skipped, "; "))
	}
	return finish(set, Plan{
		Summary: fmt.Sprintf("%s to add: %s", count(len(added), "profile"), list(added)),
		Done:    fmt.Sprintf("added %s: %s", count(len(added), "profile"), list(added)),
		Notes:   skipped,
	})
}

func pickAccounts(known []profile.Account, chosen map[string]string, wanted []string) ([]profile.Account, error) {
	if len(wanted) == 0 {
		return nil, agentError("no account was given")
	}
	for id, name := range chosen {
		if !slices.ContainsFunc(known, func(a profile.Account) bool { return a.ID == id }) {
			known = append(known, profile.Account{ID: id, Name: name, Word: name, Chosen: true})
		}
	}
	var out []profile.Account
	for _, want := range wanted {
		i := slices.IndexFunc(known, func(a profile.Account) bool { return a.Name == want || a.ID == want })
		account := profile.Account{ID: want, Name: want, Word: want}
		if i >= 0 {
			account = known[i]
		}
		if i < 0 && !profile.IsAccountID(want) {
			var names []string
			for _, a := range known {
				names = append(names, a.Name)
			}
			return nil, agentError("no account named %s", want).
				WithHint("known accounts: " + list(names) + "; a new one can be given as its 12-digit ID")
		}
		if !slices.ContainsFunc(out, func(a profile.Account) bool { return a.ID == account.ID }) {
			out = append(out, account)
		}
	}
	return out, nil
}

// rolePath finds the full path of a role from a profile that already uses it, so
// that one under a path can be asked for by its short name. The same login's
// profiles are the better guide.
func rolePath(set *profile.Set, login, name string) string {
	path := name
	for _, p := range set.All() {
		role, ok := p.Role()
		if !ok || role.Name() != name {
			continue
		}
		if p.Login() == login {
			return role.Path
		}
		if path == name {
			path = role.Path
		}
	}
	return path
}

// partitionFor is "aws" unless the account, or failing that the login, is known
// to be in another partition such as aws-us-gov.
func partitionFor(set *profile.Set, login, account string) string {
	partition := "aws"
	for _, p := range set.All() {
		role, ok := p.Role()
		if ok && role.AccountID == account {
			return role.Partition
		}
		if ok && p.Login() == login {
			partition = role.Partition
		}
	}
	return partition
}

func findRole(set *profile.Set, login string, role profile.Role) *profile.Profile {
	for _, p := range set.All() {
		existing, ok := p.Role()
		if ok && p.Login() == login && existing.AccountID == role.AccountID && existing.Path == role.Path && p.Name != profile.Default {
			return p
		}
	}
	return nil
}

func newName(set *profile.Set, account profile.Account, role profile.Role, request AddRoleRequest) (string, error) {
	name := strings.NewReplacer("{account}", account.Name, "{role}", role.Name(), "{login}", request.Login).Replace(request.Name)
	if request.Name == "" {
		name = nameLikeSibling(set, account, role, request.Login)
	}
	if name == "" {
		return "", agentError("no %s profile through %s to copy a name from", role.Name(), request.Login).
			WithHint("choose one with --name, for example --name '" + request.Login + "-{account}-{role}'")
	}
	if set.Get(name) != nil {
		return "", agentError("the new profile for %s would be called %s, which already exists", account.Name, name).
			WithHint("choose another with --name, and include {account} when adding several")
	}
	return name, checkNewName(set, name)
}

// nameLikeSibling takes a profile for the same role and login in another account
// and swaps that account's word for this one's.
func nameLikeSibling(set *profile.Set, account profile.Account, role profile.Role, login string) string {
	for _, other := range set.Accounts(nil) {
		if other.ID == account.ID {
			continue
		}
		sibling := findRole(set, login, profile.Role{AccountID: other.ID, Path: role.Path})
		if sibling == nil {
			continue
		}
		if name, ok := swapWord(sibling.Name, other.Word, account.Word); ok {
			return name
		}
	}
	return ""
}

func swapWord(name, from, to string) (string, bool) {
	boundary := `(^|[-_./])`
	pattern := regexp.MustCompile(boundary + regexp.QuoteMeta(from) + `($|[-_./])`)
	at := pattern.FindStringSubmatchIndex(name)
	if from == "" || at == nil {
		return "", false
	}
	return name[:at[3]] + to + name[at[4]:], true
}

func regionFor(set *profile.Set, login *profile.Profile, account, asked string) string {
	if asked != "" {
		return asked
	}
	fallback := login.Get(profile.Region)
	for _, p := range set.All() {
		if p.Login() != login.Name || !p.Has(profile.Region) {
			continue
		}
		if role, ok := p.Role(); ok && role.AccountID == account {
			return p.Get(profile.Region)
		}
		if fallback == "" {
			fallback = p.Get(profile.Region)
		}
	}
	return fallback
}

// lastUsing is where new profiles go: below the last one sharing the login.
func lastUsing(set *profile.Set, login *profile.Profile) *ini.Section {
	after := login.Config
	for _, p := range set.All() {
		if p.Login() == login.Name && p.Config != nil && p.Name != profile.Default {
			after = p.Config
		}
	}
	return after
}

func addSection(doc *ini.Document, after *ini.Section, header string) *ini.Section {
	if after == nil {
		return doc.Append(header)
	}
	return doc.InsertAfter(after, header)
}
