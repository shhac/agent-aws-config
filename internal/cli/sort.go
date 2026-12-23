package cli

import (
	"slices"

	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/edit"
	"github.com/shhac/agent-aws-config/internal/ini"
)

func (a *App) sortCommand() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:   "sort",
		Short: "Put default first, then the other profiles in alphabetical order",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return a.change(apply, "Already sorted.", func(v view) (edit.Plan, error) { return edit.Sort(v.snapshot.Files()) })
		},
	}
	addApplyFlag(cmd, &apply)
	return cmd
}

// place is where a section ends up. A diff of moved blocks is unreadable, so a
// change of order is shown as a list of these.
type place struct {
	Section string `json:"section"`
	Was     int    `json:"was"`
}

// moved reports whether any section changed places with another. Only sorting does
// that, and it changes nothing else, so the new order is the whole change. Added
// sections have no line of their own.
func moved(after *ini.Document) bool {
	kept := slices.DeleteFunc(after.Sections(), func(s *ini.Section) bool { return s.Line() == 0 })
	return !slices.IsSortedFunc(kept, func(a, b *ini.Section) int { return a.Line() - b.Line() })
}

func newOrder(before, after *ini.Document) []place {
	old := before.Sections()
	var out []place
	for _, s := range after.Sections() {
		was := slices.IndexFunc(old, func(o *ini.Section) bool { return o.Line() == s.Line() })
		out = append(out, place{Section: s.Name(), Was: was + 1})
	}
	return out
}
