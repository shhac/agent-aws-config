package edit

import (
	"fmt"
	"slices"

	"github.com/shhac/agent-aws-config/internal/profile"
)

// RemoveOptions says what happens to profiles that depend on a removed one.
type RemoveOptions struct {
	Cascade bool
	Repoint string
}

// Remove deletes a profile from both files.
func Remove(files profile.Files, name string, options RemoveOptions) (Plan, error) {
	set, target, err := openFor(files, name)
	if err != nil {
		return Plan{}, err
	}
	if options.Repoint != "" {
		return removeAndRepoint(set, target, options.Repoint)
	}
	dependents := set.AllUsers(name)
	if len(dependents) > 0 && !options.Cascade {
		return Plan{}, agentError("%s %s on %s: %s", count(len(dependents), "profile"), verb(len(dependents), "depends", "depend"), name, list(profile.Names(dependents))).
			WithHint(fmt.Sprintf("--cascade removes %s too; --repoint <login> moves %s to another login", them(len(dependents)), them(len(dependents))))
	}
	doomed := append([]*profile.Profile{target}, dependents...)
	var notes []string
	for _, p := range doomed {
		notes = append(notes, forgetIdleReferences(set, p.Name, doomed)...)
	}
	for _, p := range doomed {
		drop(set, p)
	}
	set = profile.NewSet(set.Files)
	for _, p := range doomed {
		notes = append(notes, unclearMentions(set, p.Name)...)
	}
	names := list(profile.Names(doomed))
	return finish(set, Plan{
		Summary: fmt.Sprintf("%s to remove: %s", count(len(doomed), "profile"), names),
		Done:    fmt.Sprintf("removed %s: %s", count(len(doomed), "profile"), names),
		Notes:   notes,
	})
}

// forgetIdleReferences clears mentions of a removed profile that had no effect,
// so that they can't take effect later. The profiles holding them are kept.
func forgetIdleReferences(set *profile.Set, name string, doomed []*profile.Profile) []string {
	var notes []string
	for _, p := range set.All() {
		if slices.Contains(doomed, p) || !forget(p, name) {
			continue
		}
		notes = append(notes, fmt.Sprintf("the AWS CLI ignored a mention of %s in %s, so that line was dropped; check %s if you use it with aws-vault", name, p.Name, p.Name))
	}
	return notes
}

func forget(p *profile.Profile, name string) bool {
	changed := false
	for _, section := range p.Sections() {
		if source, ok := section.Get(profile.SourceProfile); ok && source.Text() == name {
			changed = section.Delete(profile.SourceProfile)
		}
		process, ok := section.Get(profile.CredentialProcess)
		if ok && slices.Contains(profile.ParseCommand(p.Name, process.Text()).Names(), name) {
			changed = section.Delete(profile.CredentialProcess)
		}
	}
	return changed
}

func removeAndRepoint(set *profile.Set, target *profile.Profile, login string) (Plan, error) {
	replacement, err := find(set, login)
	if err != nil {
		return Plan{}, err
	}
	indirect := set.AllUsers(target.Name)
	if replacement == target || slices.Contains(indirect, replacement) {
		return Plan{}, agentError("%s can't take over, because it depends on %s", login, target.Name).
			WithHint("choose a login that doesn't")
	}
	oldSerial, serial := mfaFor(set, target), mfaFor(set, replacement)
	moved := set.Users(target.Name)
	var notes []string
	for _, p := range indirect {
		direct := p.Login() == target.Name
		sameDevice := oldSerial != "" && p.Get(profile.MFASerial) == oldSerial
		if !direct && !sameDevice {
			continue
		}
		if serial == "" && p.Has(profile.MFASerial) {
			notes = append(notes, fmt.Sprintf("%s has no MFA device on record, so mfa_serial was dropped from %s", login, p.Name))
		}
		setMFA(p, serial)
	}
	for _, p := range set.All() {
		redirect(p, target.Name, login)
	}
	drop(set, target)
	notes = append(notes, unclearMentions(profile.NewSet(set.Files), target.Name)...)
	if len(moved) == 0 {
		return finish(set, Plan{
			Summary: "1 profile to remove, and nothing depends on it: " + target.Name,
			Done:    "removed " + target.Name + ", which nothing depended on",
			Notes:   notes,
		})
	}
	names := list(profile.Names(moved))
	return finish(set, Plan{
		Summary: fmt.Sprintf("1 profile to remove, %s to move to %s: %s", count(len(moved), "dependent"), login, names),
		Done:    fmt.Sprintf("removed %s and moved %s to %s: %s", target.Name, count(len(moved), "dependent"), login, names),
		Notes:   notes,
	})
}
