package cli

import (
	"strings"
	"testing"
)

func TestSort(t *testing.T) {
	s := newSandbox(t)
	if text, _ := s.exec("sort"); !strings.Contains(text, `{"section":"profile reports","was":11}`) || strings.Contains(text, "diff") {
		t.Errorf("got %s", text)
	}
	s.mustRun("sort", "--apply")
	if got := firstColumn(s.mustRun("list")); !strings.HasPrefix(got, "default acme acme-backup acme-dev ") || !strings.HasSuffix(got, " acme-web-prod-vault reports") {
		t.Errorf("order is %s", got)
	}
	if !strings.Contains(s.read("config"), "\n\n# prod\n[profile acme-prod]\n") {
		t.Errorf("a comment was separated from its profile:\n%s", s.read("config"))
	}
	if got := s.mustRun("sort", "--apply"); got != "Already sorted.\n" {
		t.Errorf("got %s", got)
	}
}
