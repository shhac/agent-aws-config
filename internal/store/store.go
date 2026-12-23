// Package store reads the two AWS files and replaces them safely.
package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/shhac/lib-agent-cli/creds"
	output "github.com/shhac/lib-agent-output"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
)

const (
	privateFile fs.FileMode = 0o600
	privateDir  fs.FileMode = 0o700
)

// Store is where the files live and where backups go.
type Store struct {
	ConfigPath, CredentialsPath string
	StateDir                    string
	Now                         func() time.Time

	// beforeWrite lets tests interfere between the steps of an Apply.
	beforeWrite func(profile.File)
}

// File is one file as it was read.
type File struct {
	Path   string
	Text   string
	Mode   fs.FileMode
	Exists bool
}

// Snapshot is both files at one moment.
type Snapshot struct {
	Config, Credentials File
}

// Files parses the snapshot.
func (s Snapshot) Files() profile.Files {
	return profile.Files{Config: ini.Parse(s.Config.Text), Credentials: ini.Parse(s.Credentials.Text)}
}

// Get returns one file of the snapshot.
func (s Snapshot) Get(file profile.File) File {
	if file == profile.Config {
		return s.Config
	}
	return s.Credentials
}

// Load reads both files. One that doesn't exist reads as empty.
func (s Store) Load() (Snapshot, error) {
	config, err := read(s.ConfigPath)
	if err != nil {
		return Snapshot{}, err
	}
	credentials, err := read(s.CredentialsPath)
	return Snapshot{Config: config, Credentials: credentials}, err
}

func read(path string) (File, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return File{Path: path, Mode: privateFile}, nil
	}
	if err != nil {
		return File{}, output.Wrap(err, output.FixableByHuman)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return File{}, output.Wrap(err, output.FixableByHuman)
	}
	return File{Path: path, Text: string(data), Mode: info.Mode().Perm(), Exists: true}, nil
}

// Change is what to write.
type Change struct {
	Files profile.Files
	// Private tightens these files to owner-only access.
	Private []profile.File
	// Forget are secrets to blank out of every backup, this one included.
	Forget []string
}

type write struct {
	file profile.File
	old  File
	text string
	mode fs.FileMode
}

func (w write) needed() bool { return w.text != w.old.Text || w.mode != w.old.Mode }

// Apply backs up both files and writes the change. It returns the backup's
// directory.
func (s Store) Apply(snapshot Snapshot, change Change) (backup string, err error) {
	lock := creds.Store{Path: filepath.Join(s.StateDir, "edit")}
	if err := os.MkdirAll(s.StateDir, privateDir); err != nil {
		return "", output.Wrap(err, output.FixableByHuman)
	}
	err = lock.WithLock(func() error {
		if err := s.Ready(); err != nil {
			return err
		}
		backup, err = s.apply(snapshot, change)
		return err
	})
	return backup, err
}

func (s Store) apply(snapshot Snapshot, change Change) (string, error) {
	var writes []write
	for _, file := range profile.BothFiles {
		old := snapshot.Get(file)
		w := write{file: file, old: old, text: change.Files.Get(file).String(), mode: old.Mode}
		if slices.Contains(change.Private, file) {
			w.mode = privateFile
		}
		if err := unchanged(old); err != nil {
			return "", err
		}
		if w.needed() {
			writes = append(writes, w)
		}
	}
	backup, err := s.backUp(snapshot, change.Forget)
	if err != nil {
		return "", err
	}
	for i, w := range writes {
		if s.beforeWrite != nil {
			s.beforeWrite(w.file)
		}
		err := unchanged(w.old)
		if err == nil {
			err = replace(w.old.Path, w.text, w.mode)
		}
		if err != nil {
			return backup, undo(writes[:i], backup, err)
		}
	}
	if err := s.forget(change.Forget); err != nil {
		return backup, err
	}
	return backup, os.Remove(filepath.Join(backup, unfinished))
}

// undo puts back the files already written.
func undo(done []write, backup string, cause error) error {
	for _, w := range done {
		if err := putBack(w); err != nil {
			return output.Newf(output.FixableByHuman, "%s; %s could not be put back: %s", cause, w.old.Path, err).
				WithHint("the original is in " + backup)
		}
	}
	if err := os.Remove(filepath.Join(backup, unfinished)); err != nil {
		return err
	}
	return cause
}

// putBack leaves the file alone if something else has written to it since.
func putBack(w write) error {
	now, err := read(w.old.Path)
	if err != nil {
		return err
	}
	if now.Text != w.text {
		return errors.New("it has changed again since")
	}
	return restore(w.old)
}

func restore(old File) error {
	if !old.Exists {
		return os.Remove(old.Path)
	}
	return replace(old.Path, old.Text, old.Mode)
}

func unchanged(old File) error {
	now, err := read(old.Path)
	if err != nil {
		return err
	}
	if now.Text == old.Text && now.Exists == old.Exists {
		return nil
	}
	return output.Newf(output.FixableByRetry, "%s changed while this was running", old.Path).
		WithHint("run the command again to work from the new contents")
}

func followLinks(path string) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return target, err
	}
	if _, err := os.Lstat(path); err == nil {
		return "", output.Newf(output.FixableByHuman, "%s is a link to a file that doesn't exist", path)
	}
	return path, nil
}

// replace swaps in new contents in one step. It follows symlinks, so a file
// managed by a dotfiles repository stays linked to it.
func replace(path, text string, mode fs.FileMode) error {
	target, err := followLinks(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), privateDir); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".agent-aws-config-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	_, err = temp.WriteString(text)
	err = errors.Join(err, temp.Chmod(mode), temp.Sync(), temp.Close())
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), target)
}
