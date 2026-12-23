package edit

import (
	"fmt"
	"strings"

	"github.com/shhac/agent-aws-config/internal/profile"
)

// Rename changes a profile's name and every reference to it, in both files.
func Rename(files profile.Files, from, to string) (Plan, error) {
	set, target, err := openFor(files, from)
	if err != nil {
		return Plan{}, err
	}
	if err := checkNewName(set, to); err != nil {
		return Plan{}, err
	}
	references := 0
	var notes []string
	for _, p := range set.All() {
		if redirect(p, from, to) {
			references++
		}
	}
	notes = append(notes, unclearMentions(set, from)...)
	if target.Source() == profile.FromVault || target.Source() == profile.FromNothing {
		notes = append(notes, fmt.Sprintf("keys that aws-vault stores as %s keep that name", from))
	}
	for _, file := range profile.BothFiles {
		if section := target.Section(file); section != nil {
			section.Rename(profile.Header(file, to))
		}
	}
	return finish(set, Plan{
		Summary: fmt.Sprintf("1 profile to rename, %s to update", count(references, "reference")),
		Done:    fmt.Sprintf("renamed %s to %s and updated %s", from, to, count(references, "reference")),
		Notes:   notes,
	})
}

// unclearMentions warns about scripts that may use a name but can't be read well
// enough to update.
func unclearMentions(set *profile.Set, name string) []string {
	var notes []string
	for _, p := range set.All() {
		if profile.ParseCommand(p.Get(profile.CredentialProcess)).Mentions(name) {
			notes = append(notes, fmt.Sprintf("credential_process in %s mentions %s in a way this tool can't interpret, so check it", p.Name, name))
		}
	}
	return notes
}

// redirect points one profile's references at another name, wherever they are.
func redirect(p *profile.Profile, from, to string) bool {
	changed := false
	for _, section := range p.Sections() {
		if source, ok := section.Get(profile.SourceProfile); ok && source.Text() == from {
			section.Set(profile.SourceProfile, to)
			changed = true
		}
		process, ok := section.Get(profile.CredentialProcess)
		if !ok {
			continue
		}
		if renamed := profile.ParseCommand(process.Text()).Rename(p.Name, from, to); renamed != process.Text() {
			section.Set(profile.CredentialProcess, strings.ReplaceAll(renamed, "\n", " "))
			changed = true
		}
	}
	return changed
}
