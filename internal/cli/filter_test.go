package cli

import (
	"strings"
	"testing"
)

func firstColumn(table string) string {
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(table), "\n")[1:] {
		out = append(out, strings.Fields(line)[0])
	}
	return strings.Join(out, " ")
}

func TestListFilters(t *testing.T) {
	s := newSandbox(t)
	for args, want := range map[string]string{
		"--account prod,staging":                       "acme-staging acme-staging-ro acme-prod acme-prod-backup acme-web-prod",
		"--account prod --account 222222222222":        "acme-staging acme-staging-ro acme-prod acme-prod-backup acme-web-prod",
		"--account prod,staging --role ReadOnlyRole":   "acme-staging-ro acme-web-prod",
		"--role AdminRole,ReadOnlyRole --login acme":   "acme-dev-admin acme-dev-ro acme-staging-ro",
		"--login acme-backup":                          "acme-prod-backup",
		"--login acme-web --credentials profile":       "acme-web-prod",
		"--credentials aws-login":                      "acme-web",
		"--credentials static-keys":                    "acme acme-backup",
		"--credentials static-keys,credential-process": "acme acme-backup reports acme-web-prod-vault",
		"--region eu-west-1 --role AdminRole":          "acme-dev-admin",
	} {
		if got := firstColumn(s.mustRun(append([]string{"list"}, strings.Fields(args)...)...)); got != want {
			t.Errorf("%s\ngot  %s\nwant %s", args, got, want)
		}
	}
	if got := firstColumn(s.mustRun("list", "--credentials", "static keys")); got != "acme acme-backup" {
		t.Errorf("the form that output uses gave %s", got)
	}
}

func TestFiltersRejectValuesNothingHas(t *testing.T) {
	s := newSandbox(t)
	for args, hint := range map[string]string{
		"list --account prdo":          "choose from: dev, staging, prod",
		"list --account prod,prdo":     "choose from: dev, staging, prod",
		"list --account prod,":         "choose from: dev, staging, prod",
		"list --role ReadOnly":         "choose from: EngineerRole, AdminRole, ReadOnlyRole",
		"list --login reports":         "choose from: acme, acme-backup",
		"list --region eu-west-9":      "choose from: eu-west-1",
		"list --credentials passwords": "static-keys",
		"grid --account 444444444444":  "choose from: dev, staging, prod",
		"grid --role ReadOnly":         "choose from: EngineerRole, AdminRole, ReadOnlyRole",
	} {
		if text, code := s.run(strings.Fields(args)...); code != 1 || !strings.Contains(text, hint) {
			t.Errorf("%s: exit %d\n%s", args, code, text)
		}
	}
	if text, code := s.exec("list", "--credentials", "sso"); code != 0 || strings.TrimSpace(text) != "" {
		t.Errorf("a real kind that nothing uses: exit %d, %q", code, text)
	}
}

func TestGridFiltersKeepGapsVisible(t *testing.T) {
	s := newSandbox(t)
	want := "                prod\nacme\n  EngineerRole   ✓\n  AdminRole      ·\n  ReadOnlyRole   ·\n"
	if got := s.mustRun("grid", "--account", "prod", "--login", "acme"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	text, _ := s.exec("grid", "--account", "prod,dev", "--role", "ReadOnlyRole", "--login", "acme")
	if strings.Count(text, "\n") != 2 || !strings.Contains(text, `"account":"prod","account_id":"333333333333","profiles":[]`) {
		t.Errorf("got %s", text)
	}
}

func TestSingleValuesAreNotCompletedAsLists(t *testing.T) {
	s := newSandbox(t)
	for _, args := range [][]string{{"show", "acme,"}, {"rm", "acme", "--repoint", "acme,"}, {"grid", "add", "--login", "acme,"}} {
		if text, _ := s.exec(append([]string{"__complete"}, args...)...); strings.Contains(text, "acme,") {
			t.Errorf("%v offers %s", args, text)
		}
	}
}

func TestCompletion(t *testing.T) {
	s := newSandbox(t)
	for args, want := range map[string]string{
		"show acme-s":              "acme-staging acme-staging-ro",
		"show acme ":               "",
		"list --account ":          "dev staging prod",
		"list --account prod,":     "prod,dev prod,staging",
		"list --account prod,st":   "prod,staging",
		"list --role A":            "AdminRole",
		"list --login ":            "acme acme-backup acme-web",
		"list --region ":           "eu-west-1",
		"list --credentials st":    "static-keys",
		"list --format ":           "jsonl json yaml table",
		"grid --role R":            "ReadOnlyRole",
		"grid add --account dev,p": "dev,prod",
		"grid add --login ":        "acme acme-backup acme-web",
		"rm acme --repoint acme-b": "acme-backup",
		"accounts name p":          "prod",
	} {
		text, _ := s.exec(append([]string{"__complete"}, strings.Split(args, " ")...)...)
		got, _, found := strings.Cut(text, ":4\n")
		if !found || strings.Join(strings.Fields(got), " ") != want {
			t.Errorf("%q\ngot  %q\nwant %q", args, text, want)
		}
	}
	s.write("config", "[broken")
	s.write("credentials", "[broken")
	if text, code := s.exec("__complete", "list", "--account", ""); code != 0 || !strings.HasPrefix(text, ":4") {
		t.Errorf("broken file: exit %d, %q", code, text)
	}
}
