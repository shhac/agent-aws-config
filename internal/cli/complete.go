package cli

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/profile"
)

type completion = func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective)

// completeWith offers values read from the AWS files. Completion can't report an
// error, so an unreadable file offers nothing.
func (a *App) completeWith(values func(view) []string) completion {
	return a.complete(values, func(all []string, typed string) []string {
		return slices.DeleteFunc(slices.Clone(all), func(value string) bool { return !strings.HasPrefix(value, typed) })
	})
}

func (a *App) complete(values func(view) []string, matching func(all []string, typed string) []string) completion {
	return func(_ *cobra.Command, _ []string, typed string) ([]string, cobra.ShellCompDirective) {
		v, err := a.load()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return matching(values(v), typed), cobra.ShellCompDirectiveNoFileComp
	}
}

// afterLastComma completes the last item of a comma-separated list, leaving out
// those already in it.
func afterLastComma(values []string, typed string) []string {
	comma := strings.LastIndex(typed, ",") + 1
	done, last := typed[:comma], typed[comma:]
	var out []string
	for _, value := range values {
		if strings.HasPrefix(value, last) && !slices.Contains(strings.Split(done, ","), value) {
			out = append(out, done+value)
		}
	}
	return out
}

func (a *App) completeFlag(cmd *cobra.Command, by criterion) {
	values := func(v view) []string { return by.suggestions(v.records()) }
	complete := a.completeWith(values)
	if cmd.Flag(by.flag).Value.Type() == "stringSlice" {
		complete = a.complete(values, afterLastComma)
	}
	_ = cmd.RegisterFlagCompletionFunc(by.flag, complete)
}

func (a *App) completeProfiles() completion { return firstArgument(a.completeWith(profileNames)) }

func (a *App) completeAccounts() completion {
	return firstArgument(a.completeWith(func(v view) []string { return byAccount.suggestions(v.records()) }))
}

func profileNames(v view) []string { return profile.Names(v.set.All()) }

func firstArgument(complete completion) completion {
	return func(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return complete(cmd, args, typed)
	}
}
