package cli

import (
	"strings"
	"testing"
)

func TestRenameFollowsABrowserLoginThroughItsAdapter(t *testing.T) {
	s := newSandbox(t)
	for _, names := range [][2]string{{"acme-web", "acme-browser"}, {"acme-web-prod", "acme-browser-prod"}, {"acme-web-prod-vault", "acme-browser-prod-vault"}} {
		s.mustRun("rename", names[0], names[1], "--apply")
	}
	config := s.read("config")
	for _, want := range []string{"source_profile = acme-browser\n", "--profile acme-browser-prod --format", "source_profile = acme-browser-prod-vault\n"} {
		if !strings.Contains(config, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(config, "acme-web") {
		t.Errorf("an old name is left:\n%s", config)
	}
}
