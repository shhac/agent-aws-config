package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	output "github.com/shhac/lib-agent-output"

	"github.com/shhac/agent-aws-config/internal/profile"
)

const (
	// unfinished marks a backup whose change has not completed. Finding one later
	// means a run was interrupted between the two files.
	unfinished = "UNFINISHED"

	scrubbed = "removed-by-agent-aws-config"
)

func (s Store) backupRoot() string { return filepath.Join(s.StateDir, "backups") }

func (s Store) backUp(snapshot Snapshot, forget []string) (string, error) {
	dir, err := s.newBackupDir()
	if err != nil {
		return "", output.Wrap(err, output.FixableByHuman)
	}
	files := map[string]string{unfinished: "This change was interrupted.\n"}
	for _, file := range profile.BothFiles {
		if old := snapshot.Get(file); old.Exists {
			files[string(file)] = scrub(old.Text, forget)
		}
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), privateFile); err != nil {
			return "", output.Wrap(err, output.FixableByHuman)
		}
	}
	return dir, nil
}

func (s Store) newBackupDir() (string, error) {
	if err := os.MkdirAll(s.backupRoot(), privateDir); err != nil {
		return "", err
	}
	base := filepath.Join(s.backupRoot(), s.Now().UTC().Format("20060102T150405Z"))
	for n := 1; ; n++ {
		dir := base
		if n > 1 {
			dir = fmt.Sprintf("%s-%d", base, n)
		}
		err := os.Mkdir(dir, privateDir)
		if !errors.Is(err, fs.ErrExist) {
			return dir, err
		}
	}
}

// backups lists the directories of earlier backups, oldest first.
func (s Store) backups() ([]string, error) {
	entries, err := os.ReadDir(s.backupRoot())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() {
			out = append(out, filepath.Join(s.backupRoot(), entry.Name()))
		}
	}
	return out, err
}

// Interrupted returns the backup of a change that never finished, or "".
func (s Store) Interrupted() (string, error) {
	dirs, err := s.backups()
	if err != nil {
		return "", output.Wrap(err, output.FixableByHuman)
	}
	i := slices.IndexFunc(dirs, func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, unfinished))
		return err == nil
	})
	if i < 0 {
		return "", nil
	}
	return dirs[i], nil
}

// Ready reports why a change can't be applied at the moment, if it can't.
func (s Store) Ready() error {
	dir, err := s.Interrupted()
	if err != nil || dir == "" {
		return err
	}
	return output.New("an earlier change was interrupted, so the two files may not match", output.FixableByHuman).
		WithHint(fmt.Sprintf("compare them with the copies in %s, put back what's needed, then delete %s", dir, filepath.Join(dir, unfinished)))
}

// forget blanks secrets out of the backups this tool has made.
func (s Store) forget(secrets []string) error {
	if len(secrets) == 0 {
		return nil
	}
	dirs, err := s.backups()
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		for _, file := range profile.BothFiles {
			if err := forgetIn(filepath.Join(dir, string(file)), secrets); err != nil {
				return err
			}
		}
	}
	return nil
}

func forgetIn(path string, secrets []string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	clean := scrub(string(data), secrets)
	if clean == string(data) {
		return nil
	}
	return replace(path, clean, privateFile)
}

// scrub blanks secrets where they are set as a secret key, commented out or not.
// Nowhere else, because a short one like "test" could also be part of a name.
func scrub(text string, secrets []string) string {
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		at := strings.Index(strings.ToLower(line), profile.SecretAccessKey)
		if at < 0 {
			continue
		}
		at += len(profile.SecretAccessKey)
		value := line[at:]
		for _, secret := range secrets {
			value = strings.ReplaceAll(value, secret, scrubbed)
		}
		lines[i] = line[:at] + value
	}
	return strings.Join(lines, "")
}
