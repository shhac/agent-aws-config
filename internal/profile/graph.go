package profile

import "slices"

// Login is the profile this one gets its credentials from, or "".
func (p *Profile) Login() string {
	if p.Source() != FromProfile {
		return ""
	}
	return p.Get(SourceProfile)
}

// Chain is the profiles whose credentials are used, ending at the login.
type Chain struct {
	Profiles []*Profile
	// Missing is a source_profile that does not exist.
	Missing string
	// Loops is set when the chain comes back to itself.
	Loops bool
}

// Chain follows source_profile from a profile to its login.
func (s *Set) Chain(p *Profile) Chain {
	c := Chain{Profiles: []*Profile{p}}
	for {
		last := c.Profiles[len(c.Profiles)-1]
		next := last.Login()
		if next == "" || (next == last.Name && last.Has(AccessKeyID)) {
			return c
		}
		p := s.Get(next)
		if p == nil {
			c.Missing = next
			return c
		}
		if slices.Contains(c.Profiles, p) {
			c.Loops = true
			return c
		}
		c.Profiles = append(c.Profiles, p)
	}
}

// Users are the profiles that get their credentials through one.
func (s *Set) Users(name string) []*Profile {
	return s.filter(func(p *Profile) bool { return p.Name != name && p.uses(name) })
}

// Referrers also includes profiles whose mention of the name has no effect,
// because the other file overrides it or because they have no role.
func (s *Set) Referrers(name string) []*Profile {
	return s.filter(func(p *Profile) bool { return p.Name != name && p.refersTo(name) })
}

func (s *Set) filter(keep func(*Profile) bool) []*Profile {
	return slices.DeleteFunc(s.All(), func(p *Profile) bool { return !keep(p) })
}

func (p *Profile) uses(name string) bool {
	switch p.Source() {
	case FromProfile:
		return p.Login() == name
	case FromVault, FromProcess:
		return slices.Contains(ParseCommand(p.Get(CredentialProcess)).Names(p.Name), name)
	}
	return false
}

func (p *Profile) refersTo(name string) bool {
	for _, section := range p.Sections() {
		if source, ok := section.Get(SourceProfile); ok && source.Text() == name {
			return true
		}
		if process, ok := section.Get(CredentialProcess); ok && slices.Contains(ParseCommand(process.Text()).Names(p.Name), name) {
			return true
		}
	}
	return false
}

// AllUsers also follows the users of users.
func (s *Set) AllUsers(name string) []*Profile {
	found := map[*Profile]bool{}
	queue := s.Users(name)
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if p.Name == name || found[p] {
			continue
		}
		found[p] = true
		queue = append(queue, s.Users(p.Name)...)
	}
	return s.filter(func(p *Profile) bool { return found[p] })
}

// Names lists profile names.
func Names(profiles []*Profile) []string {
	out := make([]string, len(profiles))
	for i, p := range profiles {
		out[i] = p.Name
	}
	return out
}
