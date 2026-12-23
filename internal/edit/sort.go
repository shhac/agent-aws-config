package edit

import (
	"cmp"
	"slices"
	"strings"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
)

// Sort puts the default profile first, then the others by name, then sections
// that aren't profiles in the order they had. The AWS CLI doesn't care about order
// in the files that open accepts.
func Sort(files profile.Files) (Plan, error) {
	set, err := open(files)
	if err != nil {
		return Plan{}, err
	}
	names := map[*ini.Section]string{}
	for _, p := range set.All() {
		for _, section := range p.Sections() {
			names[section] = p.Name
		}
	}
	var sorted []string
	loose := 0
	for _, file := range profile.BothFiles {
		doc := set.Files.Get(file)
		order := doc.Sections()
		slices.SortStableFunc(order, func(a, b *ini.Section) int { return compareNames(names[a], names[b]) })
		if slices.Equal(order, doc.Sections()) {
			continue
		}
		loose += doc.Reorder(order)
		sorted = append(sorted, string(file))
	}
	if len(sorted) == 0 {
		return Plan{Files: set.Files}, nil
	}
	var notes []string
	if loose > 0 {
		notes = []string{count(loose, "comment") + " with a blank line on both sides stayed with the entry above, so check any that were headings"}
	}
	plan, err := finish(set, Plan{
		Summary:   count(len(sorted), "file") + " to sort: " + list(sorted),
		Done:      "sorted " + count(len(sorted), "file") + ": " + list(sorted),
		Notes:     notes,
		Reordered: true,
	})
	if err != nil {
		return Plan{}, err
	}
	return plan, sameBehaviour(files, plan.Files)
}

// compareNames orders profile names, with "" standing for a section that isn't a
// profile.
func compareNames(a, b string) int {
	return cmp.Or(
		cmp.Compare(rank(a), rank(b)),
		strings.Compare(strings.ToLower(a), strings.ToLower(b)),
		strings.Compare(a, b),
	)
}

func rank(name string) int {
	switch name {
	case profile.Default:
		return 0
	case "":
		return 2
	}
	return 1
}
