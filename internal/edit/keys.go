package edit

import (
	"strings"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
	"github.com/shhac/agent-aws-config/internal/shell"
)

// Keys is a long-lived key pair.
type Keys struct {
	ID, Secret string
}

// VaultProcess is the credential_process that reads a stored entry. Without its
// own empty config, aws-vault would fall back to the profile's credential_process
// when the entry is missing, and start itself again without end. AWS_VAULT is
// cleared because aws-vault refuses to run inside one of its own shells.
func VaultProcess(entry string) string {
	return "env -u AWS_VAULT AWS_CONFIG_FILE=/dev/null aws-vault export --no-session --format=json " + entry
}

// ImportKeys replaces a login's keys with a credential_process that asks
// aws-vault for them, and returns the keys for the caller to store first.
func ImportKeys(files profile.Files, login string) (Plan, Keys, error) {
	set, p, err := openFor(files, login)
	if err != nil {
		return Plan{}, Keys{}, err
	}
	if err := importable(p); err != nil {
		return Plan{}, Keys{}, err
	}
	keys := Keys{ID: p.Get(profile.AccessKeyID), Secret: p.Get(profile.SecretAccessKey)}
	for _, section := range p.Sections() {
		section.Delete(profile.AccessKeyID)
		section.Delete(profile.SecretAccessKey)
	}
	processSection(set, p).Set(profile.CredentialProcess, VaultProcess(login))
	if p.Credentials != nil && p.Credentials.Spent() {
		set.Files.Credentials.Remove(p.Credentials)
	}
	plan, err := finish(set, Plan{
		Summary: "1 key pair to move into aws-vault: " + login,
		Done:    "moved 1 key pair into aws-vault: " + login,
	})
	return plan, keys, err
}

func importable(p *profile.Profile) error {
	if shell.Quote(p.Name) != p.Name || strings.HasPrefix(p.Name, "-") {
		return agentError("%s has characters that aren't safe in a credential_process", p.Name).
			WithHint("rename it first with 'agent-aws-config rename'")
	}
	if !p.Has(profile.AccessKeyID) && !p.Has(profile.SecretAccessKey) {
		return agentError("%s has no keys in either file", p.Name).
			WithHint("'agent-aws-config doctor' lists the profiles that do")
	}
	if p.Get(profile.AccessKeyID) == "" || p.Get(profile.SecretAccessKey) == "" {
		return humanError("%s has only half of a key pair", p.Name)
	}
	if p.Has(profile.SessionToken) || p.Has(profile.SecurityToken) {
		return humanError("%s has a session token, so its keys are temporary and not worth storing", p.Name)
	}
	if p.Has(profile.RoleARN) {
		return humanError("%s has both keys and a role, and aws-vault can't stand in for the keys alone", p.Name).
			WithHint("move the keys to a profile of their own, and name that as source_profile")
	}
	if p.Has(profile.CredentialProcess) || p.Has(profile.LoginSession) || p.Source() != profile.FromKeys {
		return humanError("%s has another source of credentials besides its keys", p.Name).
			WithHint("remove whichever one isn't wanted, then try again")
	}
	for _, key := range []string{profile.AccessKeyID, profile.SecretAccessKey} {
		if v, _ := p.Lookup(key); v.Conflicts() {
			return humanError("%s has different keys in each file", p.Name).
				WithHint("the AWS CLI uses the ones in credentials; remove the others from config")
		}
	}
	return nil
}

// processSection is config, except for the default profile, whose settings there
// would be inherited by others in aws-vault.
func processSection(set *profile.Set, p *profile.Profile) *ini.Section {
	if p.Name != profile.Default {
		return ensureConfig(set, p)
	}
	if p.Credentials == nil {
		p.Credentials = set.Files.Credentials.Append(profile.Header(profile.Credentials, p.Name))
	}
	return p.Credentials
}
