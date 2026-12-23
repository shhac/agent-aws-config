package profile

import (
	"regexp"
	"slices"
	"strings"
)

// Account is an AWS account that some profile has a role in.
type Account struct {
	ID   string
	Name string
	// Word is how the account appears inside its profiles' names. It equals Name
	// unless the person chose a different one.
	Word     string
	Chosen   bool
	Profiles []*Profile
}

var accountID = regexp.MustCompile(`^\d{12}$`)

// IsAccountID reports whether text has the form of an account ID.
func IsAccountID(text string) bool { return accountID.MatchString(text) }

// Accounts lists the accounts in order of first use. chosen maps account IDs to
// names the person picked; the rest are inferred from profile names.
func (s *Set) Accounts(chosen map[string]string) []Account {
	var out []Account
	for _, p := range s.profiles {
		role, ok := p.Role()
		if !ok {
			continue
		}
		i := slices.IndexFunc(out, func(a Account) bool { return a.ID == role.AccountID })
		if i < 0 {
			out = append(out, Account{ID: role.AccountID})
			i = len(out) - 1
		}
		out[i].Profiles = append(out[i].Profiles, p)
	}
	for i := range out {
		out[i].Word = inferName(out, i)
		out[i].Name = out[i].Word
		if name, ok := chosen[out[i].ID]; ok {
			out[i].Name, out[i].Chosen = name, true
		}
	}
	return resolveClashes(out)
}

// inferName finds the word that most of an account's profiles share and no other
// account's profile uses.
func inferName(accounts []Account, index int) string {
	elsewhere := map[string]bool{}
	for i, a := range accounts {
		if i == index {
			continue
		}
		for word := range wordCounts(a.Profiles) {
			elsewhere[word] = true
		}
	}
	counts := wordCounts(accounts[index].Profiles)
	best := 0
	for word, n := range counts {
		if !elsewhere[word] {
			best = max(best, n)
		}
	}
	named := slices.DeleteFunc(slices.Clone(accounts[index].Profiles), func(p *Profile) bool { return p.Name == Default })
	if best*2 <= len(named) {
		return accounts[index].ID
	}
	for _, p := range named {
		var shared []string
		for _, word := range words(p.Name) {
			if !elsewhere[word] && counts[word] == best && !slices.Contains(shared, word) {
				shared = append(shared, word)
			}
		}
		if len(shared) > 0 {
			return strings.Join(shared, "-")
		}
	}
	return accounts[index].ID
}

func wordCounts(profiles []*Profile) map[string]int {
	counts := map[string]int{}
	for _, p := range profiles {
		if p.Name == Default {
			continue
		}
		for _, word := range slices.Compact(slices.Sorted(slices.Values(words(p.Name)))) {
			counts[word]++
		}
	}
	return counts
}

func words(name string) []string {
	return strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune("-_./ ", r) })
}

func resolveClashes(accounts []Account) []Account {
	uses := map[string]int{}
	for _, a := range accounts {
		uses[a.Name]++
	}
	for i, a := range accounts {
		if uses[a.Name] > 1 && !a.Chosen {
			accounts[i].Name = a.ID
		}
	}
	return accounts
}
