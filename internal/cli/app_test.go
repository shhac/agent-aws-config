package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/shhac/agent-aws-config/internal/shell"
)

var example = regexp.MustCompile("(?s)```\n(\\$ agent-aws-config .*?)```")

func TestDesignDocExamples(t *testing.T) {
	doc, err := os.ReadFile("../../design-docs/agent-aws-config-cli.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := example.FindAllStringSubmatch(string(doc), -1)
	if len(blocks) < 10 {
		t.Fatalf("only found %d examples", len(blocks))
	}
	for _, block := range blocks {
		s := newSandbox(t)
		for _, session := range strings.Split("\n"+strings.ReplaceAll(block[1], "\\\n", " "), "\n$ agent-aws-config ")[1:] {
			line, want, _ := strings.Cut(session, "\n")
			t.Run(line, func(t *testing.T) {
				words, _ := shell.Split(line)
				args := make([]string, len(words))
				for i, w := range words {
					args[i] = w.Text
				}
				got, _ := s.exec(args...)
				if strings.TrimSpace(want) == "" {
					return
				}
				if strings.TrimSpace(got) != strings.TrimSpace(want) {
					t.Errorf("the design doc is out of date\n--- got\n%s\n--- documented\n%s", got, want)
				}
			})
		}
	}
}

func TestNoCommandPrintsASecret(t *testing.T) {
	commands := [][]string{
		{"list"}, {"show", "acme"}, {"doctor"}, {"doctor", "--fix"}, {"sort"}, {"grid"}, {"accounts"},
		{"rename", "acme", "other"}, {"rm", "acme", "--cascade"}, {"rm", "acme", "--repoint", "acme-backup"},
		{"keys", "import", "acme"}, {"login", "replace", "acme", "--mfa-serial", "x"},
	}
	for _, args := range commands {
		for _, format := range []string{"table", "json", "jsonl", "yaml"} {
			s := newSandbox(t)
			s.write("credentials", s.read("credentials")+"# aws_secret_access_key = "+backupSecret+"\n")
			text, _ := s.run(append(slices.Clone(args), "--format", format)...)
			if text == "" {
				t.Errorf("%v %s printed nothing", args, format)
			}
			for _, secret := range []string{acmeSecret, backupSecret, "AKIAEXAMPLE"} {
				if strings.Contains(text, secret) {
					t.Errorf("%v %s printed a secret:\n%s", args, format, text)
				}
			}
		}
	}
}

func TestPreviewsWriteNothing(t *testing.T) {
	for _, args := range [][]string{
		{"doctor", "--fix"}, {"sort"}, {"rename", "acme", "other"}, {"rm", "acme", "--cascade"}, {"keys", "import", "acme"},
		{"grid", "add", "--role", "ReadOnlyRole", "--account", "prod", "--login", "acme"},
		{"login", "replace", "acme", "--mfa-serial", "x"},
	} {
		s := newSandbox(t)
		config, credentials := s.read("config"), s.read("credentials")
		if text := s.mustRun(args...); !strings.Contains(text, nothingWritten) {
			t.Errorf("%v: %s", args, text)
		}
		if s.read("config") != config || s.read("credentials") != credentials || len(s.vault) != 0 {
			t.Errorf("%v changed something", args)
		}
		if _, err := os.Stat(filepath.Join(s.home, ".local")); err == nil {
			t.Errorf("%v left a backup behind", args)
		}
	}
}

func TestJSONLinesAreTheDefault(t *testing.T) {
	s := newSandbox(t)
	if code := s.app().Run([]string{"list", "--account", "prod"}); code != 0 {
		t.Fatal(s.err.String())
	}
	lines := strings.Split(strings.TrimSpace(s.out.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], `{"profile":"acme-prod",`) {
		t.Errorf("got %q", lines)
	}
	if text, _ := s.exec("rename", "acme", "other"); !strings.HasPrefix(text, `{"applied":false,`) {
		t.Errorf("got %s", text)
	}
	if code := s.app().Run([]string{"show", "nope"}); code != 1 || !strings.Contains(s.err.String(), `"fixable_by":"agent"`) {
		t.Errorf("exit %d, stderr %q", code, s.err.String())
	}
}

func TestDoctorFixThenClean(t *testing.T) {
	s := newSandbox(t)
	s.mustRun("doctor", "--fix", "--apply")
	text, code := s.run("doctor")
	if code != 0 || strings.Contains(text, "fixable") || !strings.Contains(text, "plaintext keys") {
		t.Errorf("exit %d:\n%s", code, text)
	}
	if got := s.mustRun("doctor", "--fix"); !strings.Contains(got, "Nothing to fix") {
		t.Errorf("got %s", got)
	}
	info, _ := os.Stat(s.path("credentials"))
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode is %o", info.Mode().Perm())
	}
}

func TestDoctorStillFixesPermissionsOnABrokenFile(t *testing.T) {
	s := newSandbox(t)
	s.write("config", s.read("config")+"\n[default]\n")
	config := s.read("config")
	if text := s.mustRun("doctor", "--fix", "--apply"); !strings.Contains(text, "rejects the whole file") {
		t.Errorf("got %s", text)
	}
	if s.read("config") != config {
		t.Error("the broken file was edited")
	}
}

func TestAccountsName(t *testing.T) {
	s := newSandbox(t)
	s.mustRun("accounts", "name", "prod", "production")
	if text := s.mustRun("list", "--account", "production"); !strings.Contains(text, "acme-prod-backup") {
		t.Errorf("got %s", text)
	}
	text := s.mustRun("grid", "add", "--role", "ReadOnlyRole", "--account", "production", "--login", "acme")
	if !strings.Contains(text, "[profile acme-prod-ro]") {
		t.Errorf("a chosen name should not change how profiles are named:\n%s", text)
	}
	s.mustRun("accounts", "name", "production", "--clear")
	if text := s.mustRun("accounts"); strings.Contains(text, "production") {
		t.Errorf("got %s", text)
	}
}

func TestAccountsNameRefusesConfusingNames(t *testing.T) {
	s := newSandbox(t)
	for _, args := range [][]string{
		{"dev", "prod"}, {"dev", "a,b"}, {"dev", "a b"}, {"dev", "222222222222"}, {"dev", ""},
		{"nope", "x"}, {"dev"}, {"dev", "x", "--clear"},
	} {
		if text, code := s.run(append([]string{"accounts", "name"}, args...)...); code != 1 {
			t.Errorf("%q: exit %d\n%s", args, code, text)
		}
	}
}

func TestAccountsNameWorksBeforeTheAccountIsUsed(t *testing.T) {
	s := newSandbox(t)
	if text := s.mustRun("accounts", "name", "555555555555", "sandbox"); text != "555555555555 is now called sandbox\n" {
		t.Errorf("got %s", text)
	}
	if text, code := s.run("accounts", "name", "prod", "sandbox"); code != 1 {
		t.Errorf("two accounts share a name: %s", text)
	}
	s.mustRun("accounts", "name", "sandbox", "--clear")
	if text, code := s.run("grid", "add", "--role", "ReadOnlyRole", "--account", "sandbox", "--login", "acme"); code != 1 {
		t.Errorf("the name was not cleared: %s", text)
	}
}

func TestShowReportsAConflictWithAnEmptyValue(t *testing.T) {
	s := newSandbox(t)
	s.write("config", "[profile a]\nregion =\n")
	s.write("credentials", "[a]\nregion = r\n")
	if text := s.mustRun("show", "a"); !strings.Contains(text, "config says nothing") {
		t.Errorf("got %s", text)
	}
	if text, _ := s.exec("show", "a"); !strings.Contains(text, `"overrides":""`) {
		t.Errorf("got %s", text)
	}
}

func TestMissingFilesReadAsEmpty(t *testing.T) {
	s := newSandbox(t)
	_ = os.RemoveAll(filepath.Join(s.home, ".aws"))
	for _, command := range []string{"list", "grid", "doctor", "accounts"} {
		s.mustRun(command)
	}
}

func TestErrorsAreClassified(t *testing.T) {
	s := newSandbox(t)
	for _, args := range [][]string{{"nope"}, {"list", "--nope"}, {"login", "nope"}, {"list", "-f", "nope"}, {"rm"}} {
		if _, code := s.run(args...); code != 1 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

func TestFixKeepsAMovedSecretPrivate(t *testing.T) {
	s := newSandbox(t)
	s.write("config", "[profile p]\nregion = r\n")
	s.write("credentials", "[p]\ncredential_process = tool --token hunter2\n")
	_ = os.Chmod(s.path("credentials"), 0o600)
	text := s.mustRun("doctor", "--fix", "--apply")
	info, _ := os.Stat(s.path("config"))
	if info.Mode().Perm() != 0o600 || !strings.Contains(text, "made private: config") {
		t.Errorf("mode %o\n%s", info.Mode().Perm(), text)
	}
}

func TestShowHidesSecretsInTheLosingCopyToo(t *testing.T) {
	s := newSandbox(t)
	s.write("config", "[profile two]\naws_secret_access_key = hunter1\ncredential_process = tool --token hunter2\nregion = a\n")
	s.write("credentials", "[two]\naws_secret_access_key = hunter3\ncredential_process = tool --token hunter4\nregion = b\n")
	for _, format := range []string{"table", "json", "jsonl", "yaml"} {
		if text := s.mustRun("show", "two", "--format", format); strings.Contains(text, "hunter") || !strings.Contains(text, "tool --token") {
			t.Errorf("%s:\n%s", format, text)
		}
	}
}

func TestNewReadsTheFilesAWSWould(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, c := range [][4]string{
		{"", "", filepath.Join(home, ".aws", "config"), filepath.Join(home, ".aws", "credentials")},
		{"/x/one", "/x/two", "/x/one", "/x/two"},
		{"~/one", "~/two", filepath.Join(home, "one"), filepath.Join(home, "two")},
	} {
		t.Setenv("AWS_CONFIG_FILE", c[0])
		t.Setenv("AWS_SHARED_CREDENTIALS_FILE", c[1])
		if s := New("test").Store; s.ConfigPath != c[2] || s.CredentialsPath != c[3] {
			t.Errorf("%q %q: got %s and %s", c[0], c[1], s.ConfigPath, s.CredentialsPath)
		}
	}
}
