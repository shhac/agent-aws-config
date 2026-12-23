package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
