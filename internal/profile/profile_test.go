package profile

import (
	"strings"
	"testing"

	"github.com/shhac/agent-aws-config/internal/ini"
)

func set(config, credentials string) *Set {
	return NewSet(Files{Config: ini.Parse(config), Credentials: ini.Parse(credentials)})
}

func TestSource(t *testing.T) {
	const keys = "aws_access_key_id = k\naws_secret_access_key = s\n"
	cases := []struct {
		config, credentials string
		want                Source
	}{
		{"role_arn = r\nsource_profile = b\n", keys, FromProfile},
		{"role_arn = r\ncredential_source = Environment\n", "", FromEnvironment},
		{"role_arn = r\nweb_identity_token_file = f\n", "", FromWebIdentity},
		{"sso_session = s\n", keys, FromSSO},
		{"credential_process = p\n", keys, FromKeys},
		{"credential_process = p\n" + keys, "", FromProcess},
		{"credential_process = env -u X aws-vault export p\n", "", FromVault},
		{"login_session = l\n", "", FromLogin},
		{keys, "", FromKeys},
		{"region = r\n", "", FromNothing},
	}
	for _, c := range cases {
		if got := set("[profile p]\n"+c.config, "[p]\n"+c.credentials).Get("p").Source(); got != c.want {
			t.Errorf("config %q credentials %q: got %s want %s", c.config, c.credentials, got, c.want)
		}
	}
}

func TestHeaders(t *testing.T) {
	s := set("[default]\n[profile a]\n[profile \"b c\"]\n[d]\n[profile e f]\n[sso-session g]\n[profile \"a\"]\nregion = later\n", "[h]\n[profile i]\n")
	if got := strings.Join(Names(s.All()), "|"); got != "default|a|b c|h" {
		t.Errorf("profiles %s", got)
	}
	if len(s.Ignored) != 3 || len(s.Replaced) != 1 || s.Get("a").Get("region") != "later" {
		t.Errorf("ignored %d, replaced %d, region %q", len(s.Ignored), len(s.Replaced), s.Get("a").Get("region"))
	}
}

func TestChain(t *testing.T) {
	const role = "role_arn = arn:aws:iam::111111111111:role/R\n"
	s := set("[profile a]\n"+role+"source_profile = b\n[profile b]\n"+role+"source_profile = a\n"+
		"[profile c]\n"+role+"source_profile = gone\n[profile self]\n"+role+"source_profile = self\n"+
		"[profile d]\n"+role+"source_profile = self\n", "[self]\naws_access_key_id = k\n")
	if !s.Chain(s.Get("a")).Loops || s.Chain(s.Get("c")).Missing != "gone" {
		t.Error("loop or missing source not found")
	}
	if c := s.Chain(s.Get("d")); c.Loops || len(c.Profiles) != 2 {
		t.Errorf("a role may use its own profile's keys, got %+v", c)
	}
}

func TestAccountNames(t *testing.T) {
	arn := func(name, id string) string {
		return "[profile " + name + "]\nrole_arn = arn:aws:iam::" + id + ":role/R\nsource_profile = l\n"
	}
	one, two, three := strings.Repeat("1", 12), strings.Repeat("2", 12), strings.Repeat("3", 12)
	config := arn("co-dev", one) + arn("co-dev-ro", one) + arn("db-dev", one) + arn("oddball", one) +
		arn("co-prod", two) + arn("co-prod-ro", two) + arn("co-shared-tools", three)
	names := func(chosen map[string]string) string {
		var out []string
		for _, a := range set(config, "").Accounts(chosen) {
			out = append(out, a.Name)
		}
		return strings.Join(out, " ")
	}
	if got := names(nil); got != "dev prod shared-tools" {
		t.Errorf("got %q", got)
	}
	if got := names(map[string]string{two: "dev"}); got != one+" dev shared-tools" {
		t.Errorf("a chosen name wins a clash, got %q", got)
	}
}

func TestRecursion(t *testing.T) {
	for command, want := range map[string]bool{
		"aws-vault export --format=json p":                               true,
		"env -u AWS_VAULT aws-vault exec p -- x":                         true,
		"env AWS_CONFIG_FILE=/dev/null aws-vault export --format=json p": false,
		"aws-vault export other":                                         false,
		"aws configure export-credentials --profile p":                   false,
	} {
		if got := ParseCommand("p", command).Recurses(); got != want {
			t.Errorf("%q: got %v", command, got)
		}
	}
}
