package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
)

func newStore(t *testing.T) Store {
	t.Helper()
	dir := t.TempDir()
	s := Store{
		ConfigPath: filepath.Join(dir, "config"), CredentialsPath: filepath.Join(dir, "credentials"),
		StateDir: filepath.Join(dir, "state"),
		Now:      func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
	}
	put(t, s.ConfigPath, "[default]\nregion = a\n")
	put(t, s.CredentialsPath, "[default]\nregion = b\n")
	return s
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func load(t *testing.T, s Store) Snapshot {
	t.Helper()
	snapshot, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func both(config, credentials string) Change {
	return Change{Files: profile.Files{Config: ini.Parse(config), Credentials: ini.Parse(credentials)}}
}

func TestApplyWritesBothAndBacksUp(t *testing.T) {
	s := newStore(t)
	first, err := s.Apply(load(t, s), both("[new]\n", "[new2]\n"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Apply(load(t, s), both("[newer]\n", "[new2]\n"))
	if err != nil || first == second {
		t.Fatalf("%v, %s and %s", err, first, second)
	}
	if get(t, s.ConfigPath) != "[newer]\n" || get(t, s.CredentialsPath) != "[new2]\n" {
		t.Error("files not written")
	}
	if get(t, filepath.Join(first, "config")) != "[default]\nregion = a\n" {
		t.Error("backup differs from the original")
	}
	info, _ := os.Stat(filepath.Join(first, "credentials"))
	dir, _ := os.Stat(first)
	if info.Mode().Perm() != 0o600 || dir.Mode().Perm() != 0o700 {
		t.Errorf("backup modes %o %o", info.Mode().Perm(), dir.Mode().Perm())
	}
	if interrupted(t, s) != "" {
		t.Error("a finished change is marked unfinished")
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(s.ConfigPath), ".agent-aws-config-*"))
	if len(leftovers) != 0 {
		t.Errorf("temporary files left: %v", leftovers)
	}
}

func TestApplyRefusesAStaleSnapshot(t *testing.T) {
	s := newStore(t)
	snapshot := load(t, s)
	put(t, s.CredentialsPath, "changed")
	if _, err := s.Apply(snapshot, both("x", "y")); err == nil || !strings.Contains(err.Error(), "changed while") {
		t.Fatalf("got %v", err)
	}
	if get(t, s.ConfigPath) != "[default]\nregion = a\n" {
		t.Error("config was written")
	}
}

func TestFailedSecondWriteUndoesTheFirst(t *testing.T) {
	s := newStore(t)
	s.beforeWrite = func(file profile.File) {
		if file == profile.Credentials {
			put(t, s.CredentialsPath, "[someone-else]\n")
		}
	}
	if _, err := s.Apply(load(t, s), both("[new]\n", "[new]\n")); err == nil {
		t.Fatal("expected an error")
	}
	if get(t, s.ConfigPath) != "[default]\nregion = a\n" || get(t, s.CredentialsPath) != "[someone-else]\n" {
		t.Errorf("config %q credentials %q", get(t, s.ConfigPath), get(t, s.CredentialsPath))
	}
	if interrupted(t, s) != "" {
		t.Error("an undone change is not an interrupted one")
	}
}

func TestUndoLeavesSomeoneElsesWriteAlone(t *testing.T) {
	s := newStore(t)
	s.beforeWrite = func(file profile.File) {
		if file == profile.Credentials {
			put(t, s.ConfigPath, "[aws-login]\n")
			put(t, s.CredentialsPath, "[aws-login]\n")
		}
	}
	_, err := s.Apply(load(t, s), both("[new]\n", "[new]\n"))
	if err == nil || !strings.Contains(err.Error(), "could not be put back") || get(t, s.ConfigPath) != "[aws-login]\n" {
		t.Errorf("err %v, config %q", err, get(t, s.ConfigPath))
	}
	if interrupted(t, s) == "" {
		t.Error("files that may not match should be reported")
	}
}

func TestInterruptedChangeBlocksTheNext(t *testing.T) {
	s := newStore(t)
	func() {
		defer func() { _ = recover() }()
		crashing := s
		crashing.beforeWrite = func(file profile.File) {
			if file == profile.Credentials {
				panic("power cut")
			}
		}
		_, _ = crashing.Apply(load(t, s), both("[new]\n", "[new]\n"))
	}()
	marker := interrupted(t, s)
	if marker == "" {
		t.Fatal("no marker left")
	}
	if _, err := s.Apply(load(t, s), both("x", "y")); err == nil || !strings.Contains(err.Error(), "interrupted") {
		t.Errorf("got %v", err)
	}
}

func TestSymlinkSurvives(t *testing.T) {
	s := newStore(t)
	target := filepath.Join(filepath.Dir(s.ConfigPath), "dotfiles-config")
	if err := os.Rename(s.ConfigPath, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, s.ConfigPath); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(load(t, s), both("[new]\n", "[default]\nregion = b\n")); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Lstat(s.ConfigPath)
	if info.Mode()&os.ModeSymlink == 0 || get(t, target) != "[new]\n" {
		t.Error("the link was replaced instead of its target")
	}
}

func TestCreatesMissingFilesPrivately(t *testing.T) {
	s := newStore(t)
	_ = os.Remove(s.CredentialsPath)
	if _, err := s.Apply(load(t, s), both("[default]\nregion = a\n", "[x]\n")); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(s.CredentialsPath)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %o", info.Mode().Perm())
	}
}

func interrupted(t *testing.T, s Store) string {
	t.Helper()
	dir, err := s.Interrupted()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func shown(before, after *ini.Document) string {
	var got []string
	for _, l := range Diff(before, after) {
		got = append(got, string(l.Mark)+l.Text)
	}
	return strings.Join(got, "|")
}

func TestDiffCreditsChangesToTheRightSection(t *testing.T) {
	text := "[a]\nx = 1\nr = same\n\n[b]\nx = 1\nr = same\n\n[c]\nx = 1\nr = same\n\n[d]\nx = 1\nr = same\n"
	after := ini.Parse(text)
	s := after.Sections()
	after.Remove(s[1])
	s[2].Set("x", "2")
	after.Remove(s[3])
	after.Append("e").Set("x", "1")
	want := "-[b]|-x = 1|-r = same| [c]|-x = 1|+x = 2|+[e]|+x = 1|-[d]|-x = 1|-r = same"
	if got := shown(ini.Parse(text), after); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestDiffLeavesOutCommentsThatStay(t *testing.T) {
	const text = "[a]\nx = 1\n\n[b]\n# inside b\ny = 1\n\n# about c\n[c]\nz = 1\n"
	removed, added := ini.Parse(text), ini.Parse(text)
	removed.Remove(removed.Sections()[1])
	added.InsertAfter(added.Sections()[1], "new")
	for want, after := range map[string]*ini.Document{"-[b]|-# inside b|-y = 1": removed, "+[new]": added} {
		if got := shown(ini.Parse(text), after); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}

func TestDiffLeavesOutACommentThatEndsUpFirst(t *testing.T) {
	const text = "[a]\nx = 1\n\n# about b\n[b]\ny = 1\n"
	after := ini.Parse(text)
	after.Remove(after.Sections()[0])
	if got, want := shown(ini.Parse(text), after), "-[a]|-x = 1"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func FuzzDiffShowsExactlyTheCommentsThatChange(f *testing.F) {
	f.Add("# top\n[a]\nx = 1\n\n# about b\n[b]\n# in b\n\n# about c\n[c]\n", uint(1), uint(2))
	f.Fuzz(func(t *testing.T, text string, gone, near uint) {
		before, after := ini.Parse(text), ini.Parse(text)
		sections := after.Sections()
		if len(sections) == 0 {
			t.Skip()
		}
		after.InsertAfter(sections[near%uint(len(sections))], "new")
		after.Remove(sections[gone%uint(len(sections))])
		net := map[string]int{}
		for _, comment := range before.Comments() {
			net[comment]--
		}
		for _, comment := range after.Comments() {
			net[comment]++
		}
		for _, g := range groupsOf(before, after) {
			for _, c := range g.changes {
				left, isComment := net[c.raw]
				if isComment && left*c.step() <= 0 {
					t.Fatalf("%c%s is shown, but didn't change\n%q", c.mark, c.raw, text)
				}
				if isComment {
					net[c.raw] -= c.step()
				}
			}
		}
		for comment, left := range net {
			if left != 0 {
				t.Fatalf("%s changed by %+d without being shown\n%q", comment, left, text)
			}
		}
	})
}

func TestDiffShowsARenameWithChangesInside(t *testing.T) {
	const text = "[a]\nsource_profile = a\nr = same\n"
	after := ini.Parse(text)
	after.Sections()[0].Rename("b")
	after.Sections()[0].Set("source_profile", "b")
	if got, want := shown(ini.Parse(text), after), "-[a]|+[b]|-source_profile = a|+source_profile = b"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestDiffHidesSecretsOnNestedLines(t *testing.T) {
	const text = "[a]\ncredential_process = tool\n  --password\n  hunter2\n# old secret: hunter3\n"
	after := ini.Parse(text)
	after.Remove(after.Sections()[0])
	if got := shown(ini.Parse(text), after); strings.Contains(got, "hunter") {
		t.Errorf("got %s", got)
	}
}

func TestForgetTouchesOnlyTheSecret(t *testing.T) {
	s := newStore(t)
	s.StateDir = filepath.Join(filepath.Dir(s.ConfigPath), "odd [name]")
	const names = "[test]\nregion = latest\n"
	put(t, s.CredentialsPath, names+"aws_secret_access_key = test\n# aws_secret_access_key=test\n")
	first, err := s.Apply(load(t, s), Change{Files: load(t, s).Files()})
	if err != nil {
		t.Fatal(err)
	}
	change := both("", names)
	change.Forget = []string{"test"}
	second, err := s.Apply(load(t, s), change)
	if err != nil {
		t.Fatal(err)
	}
	want := names + "aws_secret_access_key = " + scrubbed + "\n# aws_secret_access_key=" + scrubbed + "\n"
	for _, dir := range []string{first, second} {
		if got := get(t, filepath.Join(dir, "credentials")); got != want {
			t.Errorf("got %q", got)
		}
	}
}

func TestUndoRestoresModeAndAbsence(t *testing.T) {
	interfere := func(s *Store) {
		s.beforeWrite = func(file profile.File) {
			if file == profile.Credentials {
				put(t, s.CredentialsPath, "[someone-else]\n")
			}
		}
	}
	s := newStore(t)
	interfere(&s)
	change := both("[new]\n", "[new]\n")
	change.Private = []profile.File{profile.Config}
	if _, err := s.Apply(load(t, s), change); err == nil {
		t.Fatal("expected an error")
	}
	if info, _ := os.Stat(s.ConfigPath); info.Mode().Perm() != 0o644 {
		t.Errorf("mode %o was not put back", info.Mode().Perm())
	}
	s = newStore(t)
	interfere(&s)
	_ = os.Remove(s.ConfigPath)
	if _, err := s.Apply(load(t, s), both("[new]\n", "[new]\n")); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := os.Stat(s.ConfigPath); err == nil {
		t.Error("a file that didn't exist before was left behind")
	}
}

func TestBrokenLinkIsNotReplaced(t *testing.T) {
	s := newStore(t)
	_ = os.Remove(s.ConfigPath)
	if err := os.Symlink("nowhere", s.ConfigPath); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(load(t, s), both("[new]\n", "")); err == nil || !strings.Contains(err.Error(), "doesn't exist") {
		t.Errorf("got %v", err)
	}
}

func TestASecondChangeWaitsForTheFirst(t *testing.T) {
	first := newStore(t)
	second := first
	snapshot := load(t, first)
	result := make(chan error, 1)
	first.beforeWrite = func(file profile.File) {
		if file != profile.Credentials {
			return
		}
		go func() {
			_, err := second.Apply(snapshot, both("[late]\n", "[late]\n"))
			result <- err
		}()
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := first.Apply(snapshot, both("[new]\n", "[new]\n")); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err == nil || !strings.Contains(err.Error(), "changed while") {
		t.Errorf("got %v", err)
	}
}
