package edit

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
)

// ReplaceMFA moves a login and everything that depends on it to a new device.
// from picks the device to replace when they use more than one.
func ReplaceMFA(files profile.Files, login, serial, from string) (Plan, error) {
	set, target, err := openFor(files, login)
	if err != nil {
		return Plan{}, err
	}
	if serial == "" || strings.ContainsAny(serial, " \t\r\n") {
		return Plan{}, agentError("%q is not an MFA serial", serial).
			WithHint("it looks like arn:aws:iam::<account>:mfa/<name>, or a hardware serial number")
	}
	use, err := pickDevice(mfaUses(append([]*profile.Profile{target}, set.AllUsers(login)...)), login, serial, from)
	if err != nil {
		return Plan{}, err
	}
	for _, section := range use.sections {
		section.Set(profile.MFASerial, serial)
	}
	who := list(use.profiles)
	if others := len(use.profiles) - 1; use.profiles[0] == login && others > 0 {
		who = fmt.Sprintf("%s and %d that %s on it", login, others, verb(others, "depends", "depend"))
	}
	return finish(set, Plan{
		Summary: fmt.Sprintf("mfa_serial to update on %s: %s", count(len(use.profiles), "profile"), who),
		Done:    fmt.Sprintf("updated mfa_serial on %s: %s", count(len(use.profiles), "profile"), who),
	})
}

func pickDevice(uses []mfaUse, login, serial, from string) (mfaUse, error) {
	if len(uses) == 0 {
		return mfaUse{}, agentError("neither %s nor any profile that depends on it uses MFA", login)
	}
	if from == "" && len(uses) > 1 {
		return mfaUse{}, agentError("these profiles use %d MFA devices: %s", len(uses), strings.Join(serials(uses), ", ")).
			WithHint("choose the one to replace with --from <serial>")
	}
	if from == "" {
		from = uses[0].serial
	}
	at := slices.IndexFunc(uses, func(u mfaUse) bool { return u.serial == from })
	if at < 0 {
		return mfaUse{}, agentError("%s is not used by %s or its dependents", from, login).
			WithHint("in use: " + strings.Join(serials(uses), ", "))
	}
	if from == serial {
		return mfaUse{}, agentError("%s already uses that MFA device", login)
	}
	return uses[at], nil
}

type mfaUse struct {
	serial   string
	profiles []string
	sections []*ini.Section
}

func mfaUses(profiles []*profile.Profile) []mfaUse {
	var out []mfaUse
	for _, p := range profiles {
		for _, section := range p.Sections() {
			setting, ok := section.Get(profile.MFASerial)
			if !ok {
				continue
			}
			i := slices.IndexFunc(out, func(u mfaUse) bool { return u.serial == setting.Text() })
			if i < 0 {
				out = append(out, mfaUse{serial: setting.Text()})
				i = len(out) - 1
			}
			out[i].sections = append(out[i].sections, section)
			if !slices.Contains(out[i].profiles, p.Name) {
				out[i].profiles = append(out[i].profiles, p.Name)
			}
		}
	}
	return out
}

func serials(uses []mfaUse) []string {
	out := make([]string, len(uses))
	for i, u := range uses {
		out[i] = u.serial
	}
	return out
}

func setMFA(p *profile.Profile, serial string) {
	written := false
	for _, section := range p.Sections() {
		if _, ok := section.Get(profile.MFASerial); !ok {
			continue
		}
		if serial == "" {
			section.Delete(profile.MFASerial)
			continue
		}
		section.Set(profile.MFASerial, serial)
		written = true
	}
	if written || serial == "" {
		return
	}
	// Beside the role, so that nothing new is added to config's [default].
	for _, section := range p.Sections() {
		if _, ok := section.Get(profile.RoleARN); ok {
			section.Set(profile.MFASerial, serial)
			return
		}
	}
}

// mfaFor is a login's MFA device: its own setting, or else the one that every
// profile using it agrees on.
func mfaFor(set *profile.Set, login *profile.Profile) string {
	if serial := login.Get(profile.MFASerial); serial != "" {
		return serial
	}
	found := map[string]bool{}
	serial := ""
	for _, p := range set.All() {
		if p.Login() == login.Name {
			serial = p.Get(profile.MFASerial)
			found[serial] = true
		}
	}
	if len(found) != 1 {
		return ""
	}
	return serial
}
