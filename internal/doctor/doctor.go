// Package doctor looks for problems in the AWS files.
package doctor

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/shhac/agent-aws-config/internal/edit"
	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
	"github.com/shhac/agent-aws-config/internal/secret"
	"github.com/shhac/agent-aws-config/internal/store"
)

// Level is how much a finding matters.
type Level string

const (
	Error Level = "ERROR"
	Warn  Level = "WARN"
	Info  Level = "INFO"
)

var levels = []Level{Error, Warn, Info}

// Finding is one thing worth knowing about.
type Finding struct {
	Level    Level    `json:"level"`
	Check    string   `json:"check"`
	Message  string   `json:"message"`
	Profiles []string `json:"profiles,omitempty"`
	Fixable  bool     `json:"fixable"`
	Hint     string   `json:"hint,omitempty"`
}

// Check inspects both files and returns what it finds, worst first.
func Check(snapshot store.Snapshot, interrupted string) []Finding {
	set := profile.NewSet(snapshot.Files())
	_, err := edit.Consolidate(set.Files)
	c := &checker{set: set, tidyable: err == nil}
	if interrupted != "" {
		c.add(Finding{Level: Error, Check: "interrupted", Message: "an earlier change was interrupted, so the two files may not match", Hint: "see " + interrupted})
	}
	c.syntax()
	c.permissions(snapshot)
	c.chains()
	c.keys()
	c.overlap()
	c.headers()
	c.mfa()
	c.values()
	c.processes()
	c.idle()
	slices.SortStableFunc(c.found, func(a, b Finding) int {
		return slices.Index(levels, a.Level) - slices.Index(levels, b.Level)
	})
	return c.found
}

type checker struct {
	set      *profile.Set
	tidyable bool
	found    []Finding
}

func (c *checker) add(f Finding) { c.found = append(c.found, f) }

// group reports one finding naming every profile it applies to, or nothing.
func (c *checker) group(f Finding, matches func(*profile.Profile) bool) {
	for _, p := range c.set.All() {
		if matches(p) {
			f.Profiles = append(f.Profiles, p.Name)
		}
	}
	if len(f.Profiles) == 0 {
		return
	}
	f.Message += ": " + strings.Join(f.Profiles, ", ")
	c.add(f)
}

func (c *checker) syntax() {
	for _, file := range profile.BothFiles {
		for _, p := range c.set.Files.Get(file).Problems() {
			c.add(Finding{Level: Error, Check: "syntax", Message: fmt.Sprintf("the AWS CLI rejects %s because of line %d: %s", file, p.Line, p.Message)})
		}
	}
}

func (c *checker) permissions(snapshot store.Snapshot) {
	for _, file := range Exposed(snapshot, snapshot.Files()) {
		c.add(Finding{
			Level: Error, Check: "permissions", Fixable: true,
			Message: fmt.Sprintf("%s can be read by other users (mode %04o, expected 0600)", file, snapshot.Get(file).Mode),
		})
	}
}

// Exposed lists the files that other users can open and that hold secrets, going
// by the contents given, which may be what is about to be written.
func Exposed(snapshot store.Snapshot, files profile.Files) []profile.File {
	const others fs.FileMode = 0o077
	return slices.DeleteFunc(slices.Clone(profile.BothFiles), func(file profile.File) bool {
		f := snapshot.Get(file)
		return !f.Exists || f.Mode&others == 0 || (file == profile.Config && !holdsSecrets(files.Config))
	})
}

func holdsSecrets(doc *ini.Document) bool {
	return slices.ContainsFunc(doc.Sections(), func(s *ini.Section) bool {
		return slices.ContainsFunc(s.Settings(), secret.Held)
	})
}

func (c *checker) chains() {
	for _, p := range c.set.All() {
		if !p.Has(profile.RoleARN) {
			continue
		}
		if check, message := c.roleProblem(p); message != "" {
			c.add(Finding{Level: Error, Check: check, Profiles: []string{p.Name}, Message: message})
		}
	}
}

func (c *checker) roleProblem(p *profile.Profile) (check, message string) {
	if p.Has(profile.SourceProfile) && p.Has(profile.CredentialSource) {
		return "role-source", p.Name + " has both source_profile and credential_source, and only one is allowed"
	}
	switch p.Source() {
	case profile.FromEnvironment, profile.FromWebIdentity:
		return "", ""
	case profile.FromProfile:
	default:
		return "role-source", p.Name + " has a role, but no source_profile to get credentials from"
	}
	chain := c.set.Chain(p)
	if chain.Missing != "" && len(chain.Profiles) == 1 {
		return "missing-source", fmt.Sprintf("%s names %s as source_profile, which doesn't exist", p.Name, chain.Missing)
	}
	if chain.Loops {
		last := chain.Profiles[len(chain.Profiles)-1]
		return "source-loop", fmt.Sprintf("%s never reaches a login: %s", p.Name, strings.Join(append(profile.Names(chain.Profiles), last.Login()), " → "))
	}
	return "", ""
}

func (c *checker) keys() {
	c.group(Finding{Level: Warn, Check: "plaintext-keys", Message: "plaintext keys", Hint: "see: agent-aws-config keys import"},
		func(p *profile.Profile) bool { return p.Has(profile.SecretAccessKey) })
}

func (c *checker) overlap() {
	both := func(p *profile.Profile, differ bool) bool {
		return slices.ContainsFunc(p.Values(), func(v profile.Value) bool {
			return v.Other != nil && (v.Other.Text() != v.Text()) == differ
		})
	}
	c.group(Finding{Level: Warn, Check: "conflict", Message: "the files disagree, and credentials wins", Hint: "see: agent-aws-config show <profile>"},
		func(p *profile.Profile) bool { return both(p, true) })
	c.group(Finding{Level: Warn, Check: "repeated", Fixable: c.tidyable && c.any(isRepeated), Message: "repeated in both files, with the same values"},
		func(p *profile.Profile) bool { return both(p, false) })
	c.group(Finding{Level: Warn, Check: "misplaced", Fixable: c.tidyable, Message: "settings that belong in config are only in credentials"},
		func(p *profile.Profile) bool {
			move, _ := edit.Movable(p)
			return len(move) > 0
		})
}

// isRepeated leaves out repeated keys, which --fix doesn't touch.
func isRepeated(p *profile.Profile) bool {
	_, repeated := edit.Movable(p)
	return len(repeated) > 0
}

func (c *checker) any(matches func(*profile.Profile) bool) bool {
	return slices.ContainsFunc(c.set.All(), matches)
}

func (c *checker) headers() {
	for _, stray := range c.set.Ignored {
		expected := "[profile " + stray.Name + "]"
		if stray.File == profile.Credentials {
			expected = "[" + stray.Name + "]"
		}
		c.add(Finding{Level: Warn, Check: "ignored-section", Message: fmt.Sprintf("the AWS CLI ignores [%s] in %s", stray.Section.Name(), stray.File), Hint: "a profile there is written " + expected})
	}
	for _, r := range c.set.Replaced {
		winner := c.set.Get(r.Name).Section(r.File)
		if winner.Name() == r.Section.Name() {
			continue
		}
		c.add(Finding{Level: Warn, Check: "replaced-section", Profiles: []string{r.Name}, Message: fmt.Sprintf("[%s] in %s is replaced entirely by [%s] on line %d", r.Section.Name(), r.File, winner.Name(), winner.Line())})
	}
	for _, file := range profile.BothFiles {
		for _, s := range c.set.Files.Get(file).Sections() {
			if s.Name() == "DEFAULT" {
				c.add(Finding{Level: Warn, Check: "global-default", Message: fmt.Sprintf("[DEFAULT] in %s applies to every profile", file), Hint: "[default] is the profile used when none is named"})
			}
		}
	}
}

func (c *checker) mfa() {
	c.group(Finding{Level: Warn, Check: "mfa-mismatch", Message: "a different MFA device from the login's"}, func(p *profile.Profile) bool {
		login := c.set.Get(p.Login())
		if login == nil {
			return false
		}
		mine, theirs := p.Get(profile.MFASerial), login.Get(profile.MFASerial)
		return mine != "" && theirs != "" && mine != theirs
	})
}

func (c *checker) values() {
	for _, p := range c.set.All() {
		for _, v := range p.Values() {
			if v.Key == profile.CredentialProcess || slices.Contains(profile.KeySettings, v.Key) {
				continue
			}
			if strings.Contains(v.Value, " #") || strings.Contains(v.Value, " ;") {
				c.add(Finding{Level: Warn, Check: "trailing-comment", Profiles: []string{p.Name}, Message: fmt.Sprintf("the comment after %s in %s is read as part of its value", v.Key, p.Name), Hint: "move it to its own line"})
			}
			if v.Value != "" && len(v.Nested) > 0 {
				c.add(Finding{Level: Warn, Check: "absorbed-lines", Profiles: []string{p.Name}, Message: fmt.Sprintf("the indented lines below %s in %s are read as part of its value", v.Key, p.Name), Hint: "remove the indentation"})
			}
		}
	}
}

func (c *checker) processes() {
	c.group(Finding{Level: Warn, Check: "vault-recursion", Message: "credential_process starts itself without end if the aws-vault entry goes missing", Hint: "add AWS_CONFIG_FILE=/dev/null before aws-vault"},
		func(p *profile.Profile) bool {
			return profile.ParseCommand(p.Get(profile.CredentialProcess)).Recurses(p.Name)
		})
}

func (c *checker) idle() {
	// Naming itself is deliberate: it stops aws-vault using the source_profile that
	// config's [default] sets.
	c.group(Finding{Level: Info, Check: "unused-source", Message: "without role_arn, the AWS CLI ignores source_profile (aws-vault doesn't)"},
		func(p *profile.Profile) bool {
			return p.Has(profile.SourceProfile) && !p.Has(profile.RoleARN) && p.Get(profile.SourceProfile) != p.Name
		})
	c.group(Finding{Level: Info, Check: "no-credentials", Message: "other profiles rely on these, but neither file has credentials for them", Hint: "fine if they are in aws-vault"},
		func(p *profile.Profile) bool {
			return p.Source() == profile.FromNothing && len(c.set.Users(p.Name)) > 0
		})
}
