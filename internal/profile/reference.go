package profile

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/shhac/agent-aws-config/internal/shell"
)

// Command is a parsed credential_process. owner is the profile it belongs to:
// aws-vault naming its own profile, or told to ignore the config, is naming a
// stored entry instead of a profile.
type Command struct {
	owner string
	text  string
	words []shell.Word
}

// ParseCommand reads a credential_process value.
func ParseCommand(owner, text string) Command {
	words, _ := shell.Split(text)
	return Command{owner: owner, text: text, words: words}
}

type reference struct {
	word   shell.Word
	prefix string
	vault  bool
}

func (r reference) name() string { return strings.TrimPrefix(r.word.Text, r.prefix) }

var profileVariables = []string{"AWS_PROFILE=", "AWS_DEFAULT_PROFILE="}

var vaultCommands = []string{"exec", "export", "login"}

// references finds the words that name a profile.
func (c Command) references() []reference {
	var out []reference
	for i, w := range c.words {
		if w.Text == "--profile" && i+1 < len(c.words) {
			out = append(out, reference{word: c.words[i+1]})
			continue
		}
		for _, prefix := range append([]string{"--profile="}, profileVariables...) {
			if strings.HasPrefix(w.Text, prefix) {
				out = append(out, reference{word: w, prefix: prefix})
			}
		}
	}
	if w, ok := c.vaultArgument(); ok {
		out = append(out, reference{word: w, vault: true})
	}
	return out
}

// UsesVault reports whether the command runs aws-vault.
func (c Command) UsesVault() bool { return c.vaultIndex() >= 0 }

func (c Command) vaultIndex() int {
	return slices.IndexFunc(c.words, func(w shell.Word) bool { return path.Base(w.Text) == "aws-vault" })
}

// vaultArgument is the profile given to aws-vault: the first word after the
// subcommand that is neither a flag nor a flag's value.
func (c Command) vaultArgument() (shell.Word, bool) {
	at := c.vaultIndex()
	if at < 0 {
		return shell.Word{}, false
	}
	rest := c.words[at+1:]
	sub := slices.IndexFunc(rest, func(w shell.Word) bool { return slices.Contains(vaultCommands, w.Text) })
	if sub < 0 {
		return shell.Word{}, false
	}
	rest = rest[sub+1:]
	for i := 0; i < len(rest); i++ {
		word := rest[i].Text
		if word == "--" {
			break
		}
		if !strings.HasPrefix(word, "-") {
			return rest[i], true
		}
		if vaultFlagTakesValue(word) {
			i++
		}
	}
	return shell.Word{}, false
}

func vaultFlagTakesValue(flag string) bool {
	return slices.Contains([]string{
		"-d", "--duration", "--region", "-t", "--mfa-token", "--format", "--backend",
		"--session-backend", "--prompt", "--keychain", "--browser", "--file-dir",
	}, flag)
}

// ignoresConfig reports whether aws-vault is told not to read any config, in
// which case the name it is given can only be a stored entry.
func (c Command) ignoresConfig() bool {
	return slices.ContainsFunc(c.words, func(w shell.Word) bool { return w.Text == "AWS_CONFIG_FILE=/dev/null" })
}

// Names lists the profiles the command refers to.
func (c Command) Names() []string {
	var out []string
	for _, r := range c.references() {
		if !c.namesVaultEntry(r) {
			out = append(out, r.name())
		}
	}
	return out
}

func (c Command) namesVaultEntry(r reference) bool {
	return r.vault && (c.ignoresConfig() || r.name() == c.owner)
}

// Rename returns the command with references to one profile pointing at another.
func (c Command) Rename(from, to string) string {
	var swaps []shell.Replacement
	for _, r := range c.references() {
		if r.name() == from && !c.namesVaultEntry(r) {
			swaps = append(swaps, shell.Replacement{Word: r.word, Text: r.prefix + shell.Quote(to)})
		}
	}
	return shell.Replace(c.text, swaps)
}

// Mentions reports whether the name appears somewhere this package can't
// interpret, such as inside a quoted script.
func (c Command) Mentions(name string) bool {
	known := c.references()
	whole := regexp.MustCompile(`(^|[^\w.-])` + regexp.QuoteMeta(name) + `($|[^\w.-])`)
	return slices.ContainsFunc(c.words[min(1, len(c.words)):], func(w shell.Word) bool {
		understood := slices.ContainsFunc(known, func(r reference) bool { return r.word == w })
		return !understood && whole.MatchString(w.Text)
	})
}

// Recurses reports whether resolving the command could run it again without
// end: aws-vault falls back to the profile's own credential_process when it has
// no stored entry, and that is this command.
func (c Command) Recurses() bool {
	w, ok := c.vaultArgument()
	return ok && w.Text == c.owner && !c.ignoresConfig()
}
