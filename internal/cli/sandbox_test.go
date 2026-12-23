package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shhac/agent-aws-config/internal/settings"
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

const (
	acmeSecret   = "example/secret/for/acme/not/a/real/key01"
	backupSecret = "example/secret/for/backup/not/a/real/k01"
)
