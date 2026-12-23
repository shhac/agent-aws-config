package doctor

import (
	"slices"
	"strings"

	"github.com/shhac/agent-aws-config/internal/profile"
)

// unusedLogins says nothing when no profile takes on a role, since logins are then
// what people use directly.
func (c *checker) unusedLogins() {
	if !c.any(func(p *profile.Profile) bool { return p.Login() != "" }) {
		return
	}
	c.group(Finding{Level: Info, Check: "unused-login", Message: "logins that no other profile uses", Hint: "fine if you use them directly"},
		func(p *profile.Profile) bool { return p.Name != profile.Default && isLogin(p) && !c.mentioned(p.Name) })
}

func isLogin(p *profile.Profile) bool {
	if p.Has(profile.RoleARN) {
		return false
	}
	switch p.Source() {
	case profile.FromKeys, profile.FromLogin:
		return true
	case profile.FromVault:
		return len(p.Process().Names()) == 0
	}
	return false
}

// mentioned also counts a source_profile that has no effect in the AWS CLI,
// because aws-vault follows it.
func (c *checker) mentioned(name string) bool {
	return len(c.set.Users(name)) > 0 || c.any(func(p *profile.Profile) bool {
		return p.Name != name && p.Get(profile.SourceProfile) == name
	})
}

func (c *checker) duplicates() {
	names := map[string][]string{}
	var order []string
	for _, p := range c.set.All() {
		if p.Login() == "" {
			continue
		}
		key := access(p)
		if names[key] == nil {
			order = append(order, key)
		}
		names[key] = append(names[key], p.Name)
	}
	for _, key := range order {
		if same := names[key]; len(same) > 1 {
			c.add(Finding{Level: Info, Check: "duplicate", Profiles: same, Message: "the same role, login and settings: " + strings.Join(same, ", "), Hint: "fine if you use each name"})
		}
	}
}

// access is every setting except output, which changes how results look and not
// what a profile can reach.
func access(p *profile.Profile) string {
	var settings []string
	for _, v := range p.Values() {
		if v.Key != "output" {
			settings = append(settings, v.Key+"="+v.Text())
		}
	}
	slices.Sort(settings)
	return strings.Join(settings, "\x00")
}
