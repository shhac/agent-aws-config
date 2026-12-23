// Package edit works out changes to the AWS files. It never touches the disk:
// each operation takes the current documents and returns new ones.
package edit

import (
	"fmt"
	"strings"

	output "github.com/shhac/lib-agent-output"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
)

// Plan is a proposed change. An empty Summary means there is nothing to do.
type Plan struct {
	Files   profile.Files
	Summary string
	// Done is Summary in the past tense, for after the change is made.
	Done string
	// Notes are things the change does not cover that the person should know.
	Notes []string
	// Private are files to restrict to their owner.
	Private []profile.File
}

func agentError(format string, args ...any) *output.Error {
	return output.Newf(output.FixableByAgent, format, args...)
}

func humanError(format string, args ...any) *output.Error {
	return output.Newf(output.FixableByHuman, format, args...)
}

// open copies the files for editing, refusing any that AWS reads differently
// from how they look, since an edit there could land on the wrong profile.
func open(files profile.Files) (*profile.Set, error) {
	if err := editable(files); err != nil {
		return nil, err
	}
	return profile.NewSet(files.Clone()), nil
}

func editable(files profile.Files) error {
	for _, file := range profile.BothFiles {
		doc := files.Get(file)
		if problems := doc.Problems(); len(problems) > 0 {
			return humanError("%s line %d: %s, so the AWS CLI rejects the whole file", file, problems[0].Line, problems[0].Message).
				WithHint("fix it by hand, then run 'agent-aws-config doctor'")
		}
		for _, s := range doc.Sections() {
			if s.Name() == profile.GlobalDefault {
				return humanError("%s line %d: [DEFAULT] applies to every profile, which this tool does not edit around", file, s.Line()).
					WithHint("move its settings into the profiles that need them, or into [default]")
			}
		}
	}
	if replaced := profile.NewSet(files).Replaced; len(replaced) > 0 {
		r := replaced[0]
		return humanError("%s line %d: a later section replaces this one for profile %s", r.File, r.Section.Line(), r.Name).
			WithHint("remove or merge one of the two sections by hand")
	}
	return nil
}

func finish(set *profile.Set, plan Plan) (Plan, error) {
	for _, file := range profile.BothFiles {
		if !set.Files.Get(file).Intact() {
			return Plan{}, humanError("this change would alter other settings in %s, because of how its lines are indented", file).
				WithHint("remove the indentation around the section being changed, then try again")
		}
	}
	plan.Files = set.Files
	return plan, nil
}

func find(set *profile.Set, name string) (*profile.Profile, error) {
	if p := set.Get(name); p != nil {
		return p, nil
	}
	return nil, NotFound(set, name)
}

// openFor opens the files and finds the profile an edit is about.
func openFor(files profile.Files, name string) (*profile.Set, *profile.Profile, error) {
	set, err := open(files)
	if err != nil {
		return nil, nil, err
	}
	p, err := find(set, name)
	return set, p, err
}

// NotFound is the error for a profile name that is in neither file.
func NotFound(set *profile.Set, name string) error {
	for _, stray := range set.Ignored {
		if stray.Name == name {
			return humanError("%s has a section for %s, but its header hides it from the AWS CLI", stray.File, name).
				WithHint("run 'agent-aws-config doctor' for the expected header")
		}
	}
	return agentError("no profile named %s", name).WithHint("list them with 'agent-aws-config list'")
}

func checkNewName(set *profile.Set, name string) error {
	reserved := name == profile.GlobalDefault || strings.HasPrefix(name, "profile ")
	if name == "" || reserved || name != strings.TrimSpace(name) || strings.ContainsAny(name, "[]\r\n\t\"'\\") {
		return agentError("%q can't be used as a profile name", name).
			WithHint("use letters, digits, '-', '_' and '.'")
	}
	if set.Get(name) != nil {
		return agentError("there is already a profile named %s", name)
	}
	return nil
}

func drop(set *profile.Set, p *profile.Profile) {
	for _, file := range profile.BothFiles {
		if section := p.Section(file); section != nil {
			set.Files.Get(file).Remove(section)
		}
	}
}

func ensureConfig(set *profile.Set, p *profile.Profile) *ini.Section {
	if p.Config == nil {
		p.Config = set.Files.Config.Append(profile.Header(profile.Config, p.Name))
	}
	return p.Config
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func verb(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func them(n int) string { return verb(n, "it", "them") }

func list(names []string) string { return strings.Join(names, ", ") }
