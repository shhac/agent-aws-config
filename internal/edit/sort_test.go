package edit

import (
	"slices"
	"strings"
	"testing"

	"github.com/shhac/agent-aws-config/internal/ini"
)

func TestSort(t *testing.T) {
	plan, err := Sort(files(
		"# banner\n\n# about c\n[profile c]\nx = 1\n\n[sso-session s]\ny = 1\n\n# about B\n[profile B]\n\n[default]\nregion = r\n\n[profile a]\nz = 1",
		"[b]\nk = 1\n[a]\nk = 1\n"))
	check(t, plan, err,
		"# banner\n\n[default]\nregion = r\n\n[profile a]\nz = 1\n\n# about B\n[profile B]\n\n# about c\n[profile c]\nx = 1\n\n[sso-session s]\ny = 1\n",
		"[a]\nk = 1\n[b]\nk = 1\n")
	if len(plan.Notes) != 0 {
		t.Errorf("notes %q", plan.Notes)
	}
	again, err := Sort(plan.Files)
	if err != nil || again.Summary != "" {
		t.Errorf("sorting twice: %v %q", err, again.Summary)
	}
}

func TestSortKeepsLooseCommentsWithTheEntryAbove(t *testing.T) {
	plan, err := Sort(files("[profile b]\nx = 1\n\n# heading?\n\n[profile a]\n# end\n", ""))
	check(t, plan, err, "[profile a]\n# end\n\n[profile b]\nx = 1\n\n# heading?\n", "")
	if len(plan.Notes) != 1 {
		t.Errorf("notes %q", plan.Notes)
	}
}

func TestSortRefusesFilesWhereOrderMatters(t *testing.T) {
	_, err := Sort(files("[profile \"b\"]\n[profile b]\n[profile a]\n", ""))
	refused(t, err, "replaces this one")
	_, err = Sort(files("[profile b]\nx = 1\n[profile a]\n  [profile c]\nx = 1\n[profile a2]\ny = 1\n", ""))
	refused(t, err, "how its lines are indented")
}

func FuzzSortOnlyMovesSections(f *testing.F) {
	f.Add("# top\n[profile b]\nx = 1\n\n# loose\n\n# about a\n[profile a]\ns3 =\n  y = 1", "[z]\n[default]\n# end\n")
	f.Fuzz(func(t *testing.T, config, credentials string) {
		before := files(config, credentials)
		plan, err := Sort(before)
		if err != nil {
			if strings.Contains(err.Error(), "internal error") {
				t.Fatalf("%v\n%q\n%q", err, config, credentials)
			}
			return
		}
		if got, want := contents(plan.Files.Config), contents(before.Config); !slices.Equal(got, want) {
			t.Fatalf("lines changed\ngot  %q\nwant %q", got, want)
		}
		if again, err := Sort(plan.Files); err != nil || again.Summary != "" {
			t.Fatalf("not settled after one pass: %v %q\n%q", err, again.Summary, config)
		}
	})
}

// contents is every line that isn't blank, in a fixed order.
func contents(doc *ini.Document) []string {
	lines := strings.FieldsFunc(doc.String(), func(r rune) bool { return r == '\n' || r == '\r' })
	lines = slices.DeleteFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "" })
	slices.Sort(lines)
	return lines
}
