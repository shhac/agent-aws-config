package vault

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shhac/agent-aws-config/internal/edit"
)

// fakeBinary puts an aws-vault on PATH that records how it was called.
func fakeBinary(t *testing.T, body string) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	script := "#!/bin/sh\n{ echo \"args: $*\"; /usr/bin/env; } > '" + log + "'\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "aws-vault"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return log
}

func TestRunKeepsKeysOffTheCommandLineAndIgnoresTheConfig(t *testing.T) {
	log := fakeBinary(t, "")
	t.Setenv("AWS_VAULT", "some-shell")
	t.Setenv("AWS_CONFIG_FILE", "/real/config")
	_, _ = New().Run(context.Background(), []string{"AWS_SECRET_ACCESS_KEY=hunter2"}, "add", "--env", "acme")
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	if lines[0] != "args: add --env acme" {
		t.Errorf("called with %q", lines[0])
	}
	text := string(data)
	if !strings.Contains(text, "AWS_CONFIG_FILE=/dev/null\n") || strings.Contains(text, "/real/config") || strings.Contains(text, "AWS_VAULT=") {
		t.Errorf("environment:\n%s", text)
	}
	if !strings.Contains(text, "AWS_SECRET_ACCESS_KEY=hunter2\n") {
		t.Error("the key was not passed on")
	}
}

func TestRunReportsFailures(t *testing.T) {
	fakeBinary(t, "echo 'aws-vault: error: add: locked' >&2; exit 1")
	if _, err := New().Run(context.Background(), nil, "add"); err == nil || err.Error() != "aws-vault: add: locked" {
		t.Errorf("got %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := New().Run(context.Background(), nil, "add"); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("got %v", err)
	}
}

func TestReadRejectsUnexpectedOutput(t *testing.T) {
	fakeBinary(t, "echo not json with hunter2")
	if keys, err := New().Read(context.Background(), "acme"); err == nil || strings.Contains(err.Error(), "hunter2") || keys != (edit.Keys{}) {
		t.Errorf("got %v, %v", keys, err)
	}
}
