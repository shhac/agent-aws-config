// Package profile reads the two AWS files as the AWS CLI does: one set of
// profiles, where credentials wins over config for each setting.
package profile

import (
	"slices"
	"strings"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/shell"
)

// File says which of the two files something came from.
type File string

const (
	Config      File = "config"
	Credentials File = "credentials"
)

// BothFiles is the order files are read and written in. config comes first, so
// that a setting moving out of credentials is never in neither file.
var BothFiles = []File{Config, Credentials}

const (
	AccessKeyID     = "aws_access_key_id"
	SecretAccessKey = "aws_secret_access_key"
	SessionToken    = "aws_session_token"
	// SecurityToken is the older name for a session token, still accepted.
	SecurityToken     = "aws_security_token"
	RoleARN           = "role_arn"
	SourceProfile     = "source_profile"
	CredentialSource  = "credential_source"
	CredentialProcess = "credential_process"
	WebIdentityToken  = "web_identity_token_file"
	MFASerial         = "mfa_serial"
	LoginSession      = "login_session"
	Region            = "region"
	Default           = "default"
	// GlobalDefault is a section whose settings the AWS CLI gives every profile. It
	// isn't a profile itself.
	GlobalDefault = "DEFAULT"
)

// KeySettings are the settings that belong in credentials.
var KeySettings = []string{AccessKeyID, SecretAccessKey, SessionToken, SecurityToken}

// Files is the pair of documents being read or edited.
type Files struct {
	Config, Credentials *ini.Document
}

// Clone copies both documents.
func (f Files) Clone() Files {
	return Files{Config: f.Config.Clone(), Credentials: f.Credentials.Clone()}
}

// Get returns the document for a file.
func (f Files) Get(file File) *ini.Document {
	if file == Config {
		return f.Config
	}
	return f.Credentials
}

// Profile is one name, merged from up to one section in each file.
type Profile struct {
	Name        string
	Config      *ini.Section
	Credentials *ini.Section
}

// Value is an effective setting.
type Value struct {
	ini.Setting
	From File
	// Other is the losing copy when both files have the setting.
	Other *ini.Setting
}

// Conflicts reports whether the two files give the setting different values.
func (v Value) Conflicts() bool { return v.Other != nil && v.Other.Text() != v.Text() }

// Repeated reports whether both files have the setting, with the same value.
func (v Value) Repeated() bool { return v.Other != nil && v.Other.Text() == v.Text() }

// Set is every profile in the two files.
type Set struct {
	Files    Files
	profiles []*Profile
	// Replaced are sections the AWS CLI drops because a later one has the same
	// profile name.
	Replaced []Stray
	// Ignored are sections whose header hides a profile from the AWS CLI.
	Ignored []Stray
}

// Stray is a section that does not take effect.
type Stray struct {
	File    File
	Section *ini.Section
	Name    string
}

// NewSet merges the two files.
func NewSet(files Files) *Set {
	s := &Set{Files: files}
	for _, section := range files.Config.Sections() {
		name, ok := configName(section.Name())
		if !ok {
			if !isOtherConfigSection(section.Name()) {
				s.Ignored = append(s.Ignored, Stray{Config, section, strings.TrimPrefix(section.Name(), "profile ")})
			}
			continue
		}
		p := s.ensure(name)
		if p.Config != nil {
			s.Replaced = append(s.Replaced, Stray{Config, p.Config, name})
		}
		p.Config = section
	}
	for _, section := range files.Credentials.Sections() {
		if section.Name() == GlobalDefault {
			continue
		}
		if hidden, ok := configName(section.Name()); ok && hidden != section.Name() {
			s.Ignored = append(s.Ignored, Stray{Credentials, section, hidden})
			continue
		}
		s.ensure(section.Name()).Credentials = section
	}
	return s
}

func (s *Set) ensure(name string) *Profile {
	if p := s.Get(name); p != nil {
		return p
	}
	p := &Profile{Name: name}
	s.profiles = append(s.profiles, p)
	return p
}

// All returns the profiles in file order, config first.
func (s *Set) All() []*Profile { return slices.Clone(s.profiles) }

// Get returns a profile, or nil.
func (s *Set) Get(name string) *Profile {
	i := slices.IndexFunc(s.profiles, func(p *Profile) bool { return p.Name == name })
	if i < 0 {
		return nil
	}
	return s.profiles[i]
}

// configName reads a profile name out of a config section header.
func configName(header string) (string, bool) {
	if header == Default {
		return Default, true
	}
	words, ok := shell.Split(header)
	if !ok || len(words) != 2 || words[0].Text != "profile" {
		return "", false
	}
	return words[1].Text, true
}

func isOtherConfigSection(header string) bool {
	first, _, _ := strings.Cut(header, " ")
	return slices.Contains([]string{"sso-session", "services", "plugins", "preview", GlobalDefault}, first)
}

// Header is how a profile name is written as a section in a file.
func Header(file File, name string) string {
	if file == Credentials || name == Default {
		return name
	}
	return "profile " + shell.Quote(name)
}

// Section returns the profile's section in one file, or nil.
func (p *Profile) Section(file File) *ini.Section {
	if file == Config {
		return p.Config
	}
	return p.Credentials
}

// Sections returns the sections the profile has, config first.
func (p *Profile) Sections() []*ini.Section {
	return slices.DeleteFunc([]*ini.Section{p.Config, p.Credentials}, func(s *ini.Section) bool { return s == nil })
}

// Lookup returns the effective value of a setting.
func (p *Profile) Lookup(key string) (Value, bool) {
	config, inConfig := lookup(p.Config, key)
	credentials, inCredentials := lookup(p.Credentials, key)
	switch {
	case inConfig && inCredentials:
		return Value{Setting: credentials, From: Credentials, Other: &config}, true
	case inCredentials:
		return Value{Setting: credentials, From: Credentials}, true
	case inConfig:
		return Value{Setting: config, From: Config}, true
	}
	return Value{}, false
}

func lookup(section *ini.Section, key string) (ini.Setting, bool) {
	if section == nil {
		return ini.Setting{}, false
	}
	return section.Get(key)
}

// Get returns the effective value of a setting, or "".
func (p *Profile) Get(key string) string {
	v, _ := p.Lookup(key)
	return v.Text()
}

// Process is the effective credential_process, or an empty command.
func (p *Profile) Process() Command { return ParseCommand(p.Name, p.Get(CredentialProcess)) }

// Has reports whether a setting is present in either file.
func (p *Profile) Has(key string) bool {
	_, ok := p.Lookup(key)
	return ok
}

// Values returns every effective setting, in file order.
func (p *Profile) Values() []Value {
	var out []Value
	seen := map[string]bool{}
	for _, section := range p.Sections() {
		for _, setting := range section.Settings() {
			if seen[setting.Key] {
				continue
			}
			seen[setting.Key] = true
			v, _ := p.Lookup(setting.Key)
			out = append(out, v)
		}
	}
	return out
}

// Source is where a profile's credentials come from.
type Source string

const (
	FromProfile     Source = "profile"
	FromEnvironment Source = "environment"
	FromWebIdentity Source = "web identity"
	FromSSO         Source = "sso"
	FromKeys        Source = "static keys"
	FromLogin       Source = "aws login"
	FromVault       Source = "aws-vault"
	FromProcess     Source = "credential process"
	FromNothing     Source = "none found"
)

// Sources lists every value Source can return.
var Sources = []Source{FromProfile, FromEnvironment, FromWebIdentity, FromSSO, FromKeys, FromLogin, FromVault, FromProcess, FromNothing}

// Source follows the AWS CLI's order of preference.
func (p *Profile) Source() Source {
	keys, hasKeys := p.Lookup(AccessKeyID)
	switch {
	case p.Has(RoleARN) && p.Has(WebIdentityToken):
		return FromWebIdentity
	case p.Has(RoleARN) && p.Has(SourceProfile):
		return FromProfile
	case p.Has(RoleARN) && p.Has(CredentialSource):
		return FromEnvironment
	case p.Has("sso_session") || p.Has("sso_start_url"):
		return FromSSO
	case hasKeys && keys.From == Credentials:
		return FromKeys
	case p.Has(LoginSession):
		return FromLogin
	case p.Process().UsesVault():
		return FromVault
	case p.Has(CredentialProcess):
		return FromProcess
	case hasKeys:
		return FromKeys
	}
	return FromNothing
}
