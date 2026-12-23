// Package secret hides credentials in anything that is about to be shown.
package secret

import (
	"regexp"
	"slices"
	"strings"

	output "github.com/shhac/lib-agent-output"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
	"github.com/shhac/agent-aws-config/internal/shell"
)

const hidden = output.RedactedPlaceholder

var (
	accessKey  = regexp.MustCompile(`\b(AKIA|ASIA)[A-Z0-9]{12,}\b`)
	secretName = regexp.MustCompile(`(?i)(secret|token|password|passwd|passphrase|api[-_]?key|access[-_]?key)`)
	opaque     = regexp.MustCompile(`[A-Za-z0-9+/=_-]{32,}`)
	digit      = regexp.MustCompile(`\d`)
)

// Value hides a setting's value if it is, or contains, a secret.
func Value(key, value string) string {
	if slices.Contains(profile.KeySettings, key) || (secretName.MatchString(key) && key != profile.WebIdentityToken) {
		return hidden
	}
	if key == profile.CredentialProcess {
		return command(value)
	}
	return accessKey.ReplaceAllString(value, hidden)
}

// Held reports whether a setting holds a secret.
func Held(s ini.Setting) bool { return Value(s.Key, s.Text()) != s.Text() }

// Section returns a section's lines with secrets hidden. A nested line can't be
// judged alone, since the flag naming its secret may be on the line above, so if
// any part of a setting is secret all of its nested lines are hidden.
func Section(s *ini.Section) []string {
	out := s.Lines()
	for i, parent := range s.NestedUnder() {
		setting, _ := s.Get(parent)
		if parent != "" && strings.TrimSpace(out[i]) != "" && Held(setting) {
			out[i] = indentation(out[i]) + hidden
			continue
		}
		out[i] = Line(out[i])
	}
	return out
}

func indentation(line string) string { return line[:len(line)-len(strings.TrimLeft(line, " \t"))] }

// Line hides secrets in a raw line that stands by itself. Comments are included,
// because a commented-out key is still a key.
func Line(line string) string {
	trimmed := strings.TrimSpace(line)
	at := strings.IndexAny(line, "=:")
	isComment := strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";")
	if isComment || at < 0 || strings.HasPrefix(trimmed, "[") {
		return prose(line, at)
	}
	name, value := line[:at], line[at+1:]
	bare := strings.TrimSpace(value)
	lead := value[:strings.Index(value, bare)]
	return accessKey.ReplaceAllString(name, hidden) + line[at:at+1] + lead + Value(strings.ToLower(strings.TrimSpace(name)), bare)
}

// prose hides what looks secret in text with no reliable structure. It would
// rather hide too much of a comment than show an old key.
func prose(line string, separator int) string {
	if name := secretName.FindStringIndex(line); name != nil {
		if separator > name[0] {
			return line[:separator+1] + " " + hidden
		}
		if separator >= 0 || mentionsKeySetting(line) {
			return line[:name[0]] + hidden
		}
	}
	return hideOpaque(line)
}

func mentionsKeySetting(text string) bool {
	lower := strings.ToLower(text)
	return slices.ContainsFunc(profile.KeySettings, func(key string) bool { return strings.Contains(lower, key) })
}

func hideOpaque(text string) string {
	return accessKey.ReplaceAllString(opaque.ReplaceAllStringFunc(text, func(found string) string {
		if !digit.MatchString(found) || strings.HasPrefix(found, "/") {
			return found
		}
		return hidden
	}), hidden)
}

// command hides the arguments of a credential_process that look like secrets:
// the value of a flag or variable named like one, or a long opaque string.
func command(text string) string {
	words, _ := shell.Split(text)
	var swaps []shell.Replacement
	for i, w := range words {
		follows := i > 0 && isSecretFlag(words[i-1].Text) && !strings.HasPrefix(w.Text, "-")
		if shown := argument(w.Text, follows); shown != w.Text {
			swaps = append(swaps, shell.Replacement{Word: w, Text: shown})
		}
	}
	return accessKey.ReplaceAllString(shell.Replace(text, swaps), hidden)
}

// isSecretFlag recognises a flag whose value is the next word.
func isSecretFlag(word string) bool {
	return strings.HasPrefix(word, "-") && !strings.Contains(word, "=") && secretName.MatchString(word)
}

func argument(word string, followsSecretFlag bool) string {
	if followsSecretFlag {
		return hidden
	}
	if strings.ContainsAny(word, " \t\n") {
		// A quoted script, as in sh -c '...'.
		inner := command(word)
		if inner == word {
			return word
		}
		return "'" + inner + "'"
	}
	name, value, assigned := strings.Cut(word, "=")
	if assigned && value != "" && secretName.MatchString(name) {
		return name + "=" + hidden
	}
	return hideOpaque(word)
}
