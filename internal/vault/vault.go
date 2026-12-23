// Package vault stores keys in aws-vault. Keys travel in environment variables
// and pipes, never as arguments, which other processes can read.
package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"

	output "github.com/shhac/lib-agent-output"

	"github.com/shhac/agent-aws-config/internal/edit"
)

// Runner runs aws-vault with extra environment variables and returns stdout.
type Runner func(ctx context.Context, env []string, args ...string) (string, error)

// Vault is an aws-vault installation.
type Vault struct{ Run Runner }

// New uses the aws-vault on PATH.
func New() Vault { return Vault{Run: run} }

func run(ctx context.Context, env []string, args ...string) (string, error) {
	binary, err := exec.LookPath("aws-vault")
	if err != nil {
		return "", output.New("aws-vault is not installed", output.FixableByHuman).
			WithHint("see https://github.com/ByteNess/aws-vault, or 'brew install aws-vault'")
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	// An empty config stops aws-vault resolving a profile when all that is wanted
	// is the stored entry, and AWS_VAULT makes it refuse to run at all.
	kept := slices.DeleteFunc(os.Environ(), func(v string) bool {
		return strings.HasPrefix(v, "AWS_VAULT=") || strings.HasPrefix(v, "AWS_CONFIG_FILE=")
	})
	cmd.Env = append(append(kept, "AWS_CONFIG_FILE="+os.DevNull), env...)
	cmd.Stdin = os.Stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimPrefix(strings.TrimSpace(stderr.String()), "aws-vault: error: ")
		if message == "" {
			message = err.Error()
		}
		return "", output.Newf(output.FixableByHuman, "aws-vault: %s", message)
	}
	return stdout.String(), nil
}

// Has reports whether an entry is stored under a name.
func (v Vault) Has(ctx context.Context, entry string) (bool, error) {
	listed, err := v.Run(ctx, nil, "list", "--credentials")
	if err != nil {
		return false, err
	}
	return slices.Contains(strings.Fields(listed), entry), nil
}

// Read returns the keys stored under a name.
func (v Vault) Read(ctx context.Context, entry string) (edit.Keys, error) {
	exported, err := v.Run(ctx, nil, "export", "--no-session", "--format=json", entry)
	if err != nil {
		return edit.Keys{}, err
	}
	var stored struct{ AccessKeyID, SecretAccessKey string }
	if err := json.Unmarshal([]byte(exported), &stored); err != nil {
		return edit.Keys{}, errors.New("aws-vault returned something that isn't JSON")
	}
	return edit.Keys{ID: stored.AccessKeyID, Secret: stored.SecretAccessKey}, nil
}

// Store saves keys and reads them back to be sure. aws-vault replaces an
// existing entry without asking, so callers must check first.
func (v Vault) Store(ctx context.Context, entry string, keys edit.Keys) error {
	env := []string{"AWS_ACCESS_KEY_ID=" + keys.ID, "AWS_SECRET_ACCESS_KEY=" + keys.Secret}
	if _, err := v.Run(ctx, env, "add", "--env", "--no-add-config", entry); err != nil {
		return err
	}
	stored, err := v.Read(ctx, entry)
	if err != nil {
		return err
	}
	if stored != keys {
		return output.New("aws-vault did not return the same keys it was given", output.FixableByHuman).
			WithHint("the AWS files have not been changed")
	}
	return nil
}
