package edit

import (
	"errors"
	"fmt"
	"slices"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
)

// Consolidate moves settings that belong in config out of credentials. Keys
// stay where they are, and so does anything the two files disagree about.
func Consolidate(files profile.Files) (Plan, error) {
	set, err := open(files)
	if err != nil {
		return Plan{}, err
	}
	var changed []string
	for _, p := range set.All() {
		if consolidate(set, p) {
			changed = append(changed, p.Name)
		}
	}
	if len(changed) == 0 {
		return Plan{Files: set.Files}, nil
	}
	plan, err := finish(set, Plan{
		Summary: fmt.Sprintf("%s to tidy: %s", count(len(changed), "profile"), list(changed)),
		Done:    fmt.Sprintf("tidied %s: %s", count(len(changed), "profile"), list(changed)),
	})
	if err != nil {
		return Plan{}, err
	}
	return plan, sameBehaviour(files, plan.Files)
}

// Movable splits the settings a profile keeps in credentials that Consolidate
// can deal with: those to move to config, and those config already has. Nothing
// is moved for the default profile, because others would inherit it in aws-vault.
func Movable(p *profile.Profile) (move, repeated []string) {
	if p.Credentials == nil {
		return nil, nil
	}
	for _, setting := range p.Credentials.Settings() {
		if slices.Contains(profile.KeySettings, setting.Key) {
			continue
		}
		v, _ := p.Lookup(setting.Key)
		switch {
		case v.Other == nil && p.Name != profile.Default:
			move = append(move, setting.Key)
		case v.Other != nil && v.Other.Text() == v.Text():
			repeated = append(repeated, setting.Key)
		}
	}
	return move, repeated
}

func consolidate(set *profile.Set, p *profile.Profile) bool {
	move, repeated := Movable(p)
	if len(move)+len(repeated) == 0 {
		return false
	}
	for _, key := range move {
		ensureConfig(set, p).CopyFrom(p.Credentials, key)
	}
	for _, key := range append(move, repeated...) {
		p.Credentials.Delete(key)
	}
	if p.Credentials.Spent() {
		set.Files.Credentials.Remove(p.Credentials)
	}
	return true
}

// sameBehaviour is the promise Consolidate and Sort make, checked every time rather
// than only in tests: every profile resolves to what it did before.
func sameBehaviour(before, after profile.Files) error {
	old, updated := profile.NewSet(before), profile.NewSet(after)
	if len(old.All()) != len(updated.All()) {
		return errors.New("internal error: this would have added or removed a profile, so nothing was changed")
	}
	if !slices.EqualFunc(inherited(old), inherited(updated), func(a, b ini.Setting) bool { return a.Key == b.Key && a.Text() == b.Text() }) {
		return errors.New("internal error: this would have changed what aws-vault applies to every profile, so nothing was changed")
	}
	for _, p := range old.All() {
		now := updated.Get(p.Name)
		if now == nil || now.Source() != p.Source() || !sameValues(p, now) {
			return fmt.Errorf("internal error: this would have changed how %s behaves, so nothing was changed", p.Name)
		}
	}
	return nil
}

// inherited is what aws-vault applies to every profile.
func inherited(set *profile.Set) []ini.Setting {
	p := set.Get(profile.Default)
	if p == nil || p.Config == nil {
		return nil
	}
	return p.Config.Settings()
}

func sameValues(a, b *profile.Profile) bool {
	if len(a.Values()) != len(b.Values()) {
		return false
	}
	return !slices.ContainsFunc(a.Values(), func(v profile.Value) bool {
		now, ok := b.Lookup(v.Key)
		return !ok || now.Text() != v.Text()
	})
}
