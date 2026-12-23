package cli

import (
	"slices"
	"strings"

	output "github.com/shhac/lib-agent-output"
	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/profile"
)

// criterion is something profiles can be filtered by.
type criterion struct {
	flag, usage string
	// of gives the values a profile answers to, the one to suggest first.
	of func(profileRecord) []string
	// kinds are values that are valid even if no profile has them.
	kinds []string
}

var (
	byLogin = criterion{
		flag: "login", usage: "Only profiles that get their credentials from these",
		of: func(r profileRecord) []string { return []string{r.SourceProfile} },
	}
	byAccount = criterion{
		flag: "account", usage: "Only these accounts, by name or ID",
		of: func(r profileRecord) []string { return []string{r.Account, r.AccountID} },
	}
	byRole = criterion{
		flag: "role", usage: "Only these roles",
		of: func(r profileRecord) []string { return []string{r.Role} },
	}
	byRegion = criterion{
		flag: "region", usage: "Only these regions",
		of: func(r profileRecord) []string { return []string{r.Region} },
	}
	byCredentials = criterion{
		flag: "credentials", usage: "Only these kinds of credentials, such as static-keys",
		of:    func(r profileRecord) []string { return []string{hyphenated(r.Credentials), r.Credentials} },
		kinds: credentialKinds(),
	}
)

func credentialKinds() []string {
	kinds := make([]string, len(profile.Sources))
	for i, source := range profile.Sources {
		kinds[i] = hyphenated(string(source))
	}
	return kinds
}

// hyphenated saves quoting a value on the command line.
func hyphenated(text string) string { return strings.ReplaceAll(text, " ", "-") }

// suggestions are the values worth offering, in the order the files have them.
func (c criterion) suggestions(records []profileRecord) []string {
	out := slices.Clone(c.kinds)
	for _, r := range records {
		if value := c.of(r)[0]; value != "" && !slices.Contains(out, value) {
			out = append(out, value)
		}
	}
	return out
}

type condition struct {
	criterion
	wanted []string
}

func (c *condition) matches(r profileRecord) bool {
	return len(c.wanted) == 0 || slices.ContainsFunc(c.of(r), func(value string) bool {
		return value != "" && slices.Contains(c.wanted, value)
	})
}

// filter keeps what matches every condition. A condition's values are
// alternatives.
type filter []*condition

func (a *App) addFilter(cmd *cobra.Command, criteria ...criterion) filter {
	var f filter
	for _, by := range criteria {
		c := &condition{criterion: by}
		cmd.Flags().StringSliceVar(&c.wanted, c.flag, nil, c.usage+" (comma-separated)")
		a.completeFlag(cmd, c.flag, by)
		f = append(f, c)
	}
	return f
}

func (f filter) matches(r profileRecord) bool {
	return !slices.ContainsFunc(f, func(c *condition) bool { return !c.matches(r) })
}

// check rejects a value that nothing has, since an empty result would hide a
// typo.
func (f filter) check(records []profileRecord) error {
	for _, c := range f {
		for _, value := range c.wanted {
			exists := slices.Contains(c.kinds, value) || slices.ContainsFunc(records, func(r profileRecord) bool {
				return value != "" && slices.Contains(c.of(r), value)
			})
			if exists {
				continue
			}
			err := output.Newf(output.FixableByAgent, "no profile matches --%s %q", c.flag, value)
			if known := c.suggestions(records); len(known) > 0 {
				return err.WithHint("choose from: " + strings.Join(known, ", "))
			}
			return err
		}
	}
	return nil
}
