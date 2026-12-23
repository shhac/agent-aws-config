// Package settings holds the few things this tool remembers itself.
package settings

import (
	"path/filepath"

	"github.com/shhac/lib-agent-cli/creds"
)

// Settings is the stored document.
type Settings struct {
	// Accounts maps account IDs to the names a person chose for them.
	Accounts map[string]string `json:"accounts,omitempty"`
}

// File is where the settings live.
type File struct{ Dir string }

func (f File) store() creds.Store {
	return creds.Store{Path: filepath.Join(f.Dir, "config.json"), Overlay: true}
}

// Load reads the settings. None saved yet reads as empty.
func (f File) Load() (Settings, error) {
	var s Settings
	err := f.store().Load(&s)
	return s, err
}

// NameAccount saves a name, or forgets it when name is empty.
func (f File) NameAccount(id, name string) error {
	var s Settings
	return f.store().Update(&s, func() error {
		if s.Accounts == nil {
			s.Accounts = map[string]string{}
		}
		if name == "" {
			delete(s.Accounts, id)
			return nil
		}
		s.Accounts[id] = name
		return nil
	})
}
