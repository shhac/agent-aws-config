package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shhac/agent-aws-config/internal/settings"
	"github.com/shhac/agent-aws-config/internal/shell"
	"github.com/shhac/agent-aws-config/internal/store"
	"github.com/shhac/agent-aws-config/internal/vault"
)

type sandbox struct {
	t        *testing.T
	home     string
	vault    map[string][2]string
	out, err bytes.Buffer

	// vaultFails names a call that should fail, such as "add acme".
	vaultFails string
	// vaultCorrupts makes the vault store something other than it was given.
	vaultCorrupts bool
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	s := &sandbox{t: t, home: t.TempDir(), vault: map[string][2]string{}}
	for _, name := range []string{"config", "credentials"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		s.write(name, string(data))
	}
	return s
}

func (s *sandbox) path(name string) string { return filepath.Join(s.home, ".aws", name) }

func (s *sandbox) write(name, text string) {
	s.t.Helper()
	if err := os.MkdirAll(filepath.Join(s.home, ".aws"), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(s.path(name), []byte(text), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sandbox) read(name string) string {
	s.t.Helper()
	data, err := os.ReadFile(s.path(name))
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

// fakeVault behaves like aws-vault for the calls this tool makes.
func (s *sandbox) fakeVault(_ context.Context, env []string, args ...string) (string, error) {
	entry := args[len(args)-1]
	if s.vaultFails != "" && s.vaultFails == args[0]+" "+entry {
		return "", errors.New("vault says no")
	}
	switch args[0] {
	case "list":
		names := []string{}
		for name := range s.vault {
			names = append(names, name)
		}
		return strings.Join(names, "\n"), nil
	case "add":
		s.vault[entry] = [2]string{strings.TrimPrefix(env[0], "AWS_ACCESS_KEY_ID="), strings.TrimPrefix(env[1], "AWS_SECRET_ACCESS_KEY=")}
		if s.vaultCorrupts {
			s.vault[entry] = [2]string{"corrupt", "corrupt"}
		}
		return "", nil
	case "export":
		keys, ok := s.vault[entry]
		if !ok {
			return "", errors.New("no entry")
		}
		return `{"Version":1,"AccessKeyId":"` + keys[0] + `","SecretAccessKey":"` + keys[1] + `"}`, nil
	}
	return "", errors.New("unexpected aws-vault " + args[0])
}

func (s *sandbox) app() *App {
	s.out.Reset()
	s.err.Reset()
	state := filepath.Join(s.home, ".local", "state", appName)
	return &App{
		Store: store.Store{
			ConfigPath: s.path("config"), CredentialsPath: s.path("credentials"), StateDir: state,
			Now: func() time.Time { return time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC) },
		},
		Settings: settings.File{Dir: filepath.Join(s.home, ".config", appName)},
		Vault:    vault.Vault{Run: s.fakeVault},
		Out:      &s.out, Err: &s.err, Home: s.home, Version: "test",
	}
}

// exec runs a command and returns everything printed.
func (s *sandbox) exec(args ...string) (string, int) {
	code := s.app().Run(args)
	return s.out.String() + s.err.String(), code
}

// run is exec with the output a person would ask for.
func (s *sandbox) run(args ...string) (string, int) {
	if !slices.Contains(args, "--format") && !slices.Contains(args, "-f") {
		args = append(slices.Clone(args), "--format", "table")
	}
	return s.exec(args...)
}

func (s *sandbox) mustRun(args ...string) string {
	s.t.Helper()
	text, code := s.run(args...)
	if code != 0 {
		s.t.Fatalf("%s: exit %d\n%s", strings.Join(args, " "), code, text)
	}
	return text
}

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

const (
	acmeSecret   = "example/secret/for/acme/not/a/real/key01"
	backupSecret = "example/secret/for/backup/not/a/real/k01"
)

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

func TestKeysImport(t *testing.T) {
	s := newSandbox(t)
	s.mustRun("rename", "acme-dev", "acme-development", "--apply")
	s.mustRun("keys", "import", "acme", "--apply")
	if got := s.vault["acme"]; got != [2]string{"AKIAEXAMPLEACME00001", acmeSecret} {
		t.Errorf("vault holds %v", got)
	}
	_ = filepath.WalkDir(s.home, func(path string, entry os.DirEntry, _ error) error {
		if entry.IsDir() {
			return nil
		}
		if data, _ := os.ReadFile(path); strings.Contains(string(data), acmeSecret) {
			t.Errorf("%s still holds the secret", path)
		}
		return nil
	})
	if !strings.Contains(s.read("credentials"), backupSecret) {
		t.Error("another login's keys were touched")
	}
}

func TestKeysImportNeverOverwritesOtherKeys(t *testing.T) {
	s := newSandbox(t)
	live := [2]string{"AKIAEXAMPLELIVE12345", "live"}
	s.vault["acme"] = live
	before := s.read("credentials")
	text, code := s.run("keys", "import", "acme", "--apply")
	if code != 1 || !strings.Contains(text, "ending 2345 there") || s.vault["acme"] != live || s.read("credentials") != before {
		t.Fatalf("exit %d, vault %v\n%s", code, s.vault, text)
	}
	s.mustRun("keys", "import", "acme", "--apply", "--replace")
	if s.vault["acme-replaced-20260102T150405Z"] != live || s.vault["acme"][1] != acmeSecret {
		t.Errorf("vault %v", s.vault)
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

func TestKeysSurviveEveryVaultFailure(t *testing.T) {
	live := [2]string{"AKIAEXAMPLELIVE12345", "live"}
	const kept = "acme-replaced-20260102T150405Z"
	for _, c := range []struct {
		fails    string
		corrupts bool
		occupied bool
	}{
		{fails: "list --credentials"}, {fails: "add acme"}, {fails: "export acme"}, {corrupts: true},
		{fails: "list --credentials", occupied: true}, {fails: "export acme", occupied: true},
		{fails: "add " + kept, occupied: true}, {fails: "export " + kept, occupied: true},
	} {
		s := newSandbox(t)
		s.vaultFails, s.vaultCorrupts = c.fails, c.corrupts
		if c.occupied {
			s.vault["acme"] = live
		}
		config, credentials := s.read("config"), s.read("credentials")
		text, code := s.run("keys", "import", "acme", "--apply", "--replace")
		if code != 1 || s.read("config") != config || s.read("credentials") != credentials {
			t.Errorf("%+v: exit %d, or the files changed\n%s", c, code, text)
		}
		if c.occupied && s.vault["acme"] != live {
			t.Errorf("%+v: the live key was lost", c)
		}
	}
}

func TestKeysImportWaitsForAnInterruptedChange(t *testing.T) {
	s := newSandbox(t)
	dir := filepath.Join(s.home, ".local", "state", appName, "backups", "earlier")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "UNFINISHED"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if text, code := s.run("keys", "import", "acme", "--apply"); code != 1 || len(s.vault) != 0 {
		t.Errorf("exit %d, vault %v\n%s", code, s.vault, text)
	}
	if text, code := s.run("doctor"); code != 1 || !strings.Contains(text, "interrupted") {
		t.Errorf("exit %d\n%s", code, text)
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

func TestKeysImportFinishesWhenTheVaultAlreadyHasThem(t *testing.T) {
	s := newSandbox(t)
	s.vault["acme"] = [2]string{"AKIAEXAMPLEACME00001", acmeSecret}
	if text := s.mustRun("keys", "import", "acme", "--apply"); !strings.Contains(text, "already held") {
		t.Errorf("got %s", text)
	}
	if strings.Contains(s.read("credentials"), acmeSecret) || len(s.vault) != 1 {
		t.Errorf("the secret is still in the file, or the vault changed: %d entries", len(s.vault))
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
