package doctor

import (
	"strings"
	"testing"

	"github.com/shhac/agent-aws-config/internal/store"
)

func TestCheck(t *testing.T) {
	const (
		role    = "role_arn = arn:aws:iam::111111111111:role/R\n"
		keys    = "aws_access_key_id = k\naws_secret_access_key = s\n"
		login   = "login_session = arn:aws:iam::111111111111:user/u\n"
		chain   = role + "source_profile = l\n"
		vaulted = "credential_process = env AWS_CONFIG_FILE=/dev/null aws-vault export "
	)
	cases := []struct {
		name, config, credentials string
		want                      string
	}{
		{"clean", "[default]\nregion = r\n[sso-session s]\n[services x]\n", "", ""},
		{"environment role", "[profile a]\n" + role + "credential_source = Environment\n", "", ""},
		{"web identity role", "[profile a]\n" + role + "web_identity_token_file = f\n", "", ""},
		{"web identity wins over a source", "[profile a]\n" + role + "web_identity_token_file = f\nsource_profile = gone\n", "", ""},
		{"empty source", "[profile a]\n" + role + "source_profile =\n", "", "ERROR role-source a"},
		{"global default in credentials", "", "[DEFAULT]\noutput = json\n", "WARN global-default"},
		{"syntax", "[default]\n[default]\n", "", "ERROR syntax"},
		{"missing source", "[profile a]\n" + role + "source_profile = gone\n", "", "ERROR missing-source a"},
		{"loop", "[profile a]\n" + role + "source_profile = b\n[profile b]\n" + role + "source_profile = a\n", "", "ERROR source-loop a|ERROR source-loop b"},
		{"no source", "[profile a]\n" + role, "", "ERROR role-source a"},
		{"two sources", "[profile a]\n" + role + "source_profile = a\ncredential_source = Environment\n", "", "ERROR role-source a"},
		{"keys", "", "[a]\n" + keys, "WARN plaintext-keys a"},
		{"repeated keys can't be fixed", "[profile a]\n" + keys, "[a]\n" + keys, "WARN plaintext-keys a|WARN repeated a"},
		{"repeated", "[default]\nregion = r\n", "[default]\nregion = r\n", "WARN repeated default fixable"},
		{"conflict", "[default]\nregion = r\n", "[default]\nregion = q\n", "WARN conflict default"},
		{"misplaced", "", "[a]\nregion = r\n", "WARN misplaced a fixable"},
		{"default is left where it is", "", "[default]\nregion = r\n", ""},
		{"ignored in config", "[a]\n", "", "WARN ignored-section"},
		{"ignored in credentials", "", "[profile a]\n", "WARN ignored-section"},
		{"replaced", "[profile a]\n[profile \"a\"]\n", "", "WARN replaced-section a"},
		{"global default", "[DEFAULT]\nregion = r\n", "", "WARN global-default"},
		{"mfa", "[profile l]\nmfa_serial = one\n[profile a]\n" + role + "source_profile = l\nmfa_serial = two\n", "", "WARN mfa-mismatch a|INFO no-credentials l"},
		{"trailing comment", "[default]\nregion = r # here\n", "", "WARN trailing-comment default"},
		{"absorbed", "[default]\nregion = r\n  output = json\ns3 =\n  x = 1\n", "", "WARN absorbed-lines default"},
		{"recursion", "[profile a]\ncredential_process = aws-vault export --format=json a\n", "", "WARN vault-recursion a"},
		{"idle source", "[profile a]\nsource_profile = b\n[profile b]\n", "", "INFO unused-source a"},
		{"unused login", "[default]\n" + chain + "[profile l]\n" + login + "[profile spare]\n" + login, "", "INFO unused-login spare"},
		{"unused login in aws-vault", "[default]\n" + chain + "[profile l]\n" + login + "[profile spare]\n" + vaulted + "spare\n[profile bridge]\ncredential_process = aws-vault export l\n", "", "INFO unused-login spare"},
		{"default is never an unused login", "[default]\n" + login + "[profile l]\n" + login + "[profile a]\n" + chain, "", ""},
		{"logins used directly", "[profile a]\n" + login + "[profile b]\n" + login, "", ""},
		{"login that only aws-vault follows", "[default]\n" + chain + "[profile l]\n" + login + "[profile m]\n" + login + "[profile v]\nsource_profile = m\n", "", "INFO unused-source v"},
		{"duplicates", "[default]\noutput = json\n" + chain + "[profile l]\n" + login + "[profile a]\n" + chain, "", "INFO duplicate default,a"},
		{"same role in another region", "[default]\nregion = r\n" + chain + "[profile l]\n" + login + "[profile a]\nregion = q\n" + chain, "", ""},
		{"same role through another login", "[default]\n" + chain + "[profile l]\n" + login + "[profile m]\n" + login + "[profile a]\n" + role + "source_profile = m\n", "", ""},
		{"self-reference for aws-vault", "[profile a]\nsource_profile = a\n", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			snapshot := store.Snapshot{
				Config:      store.File{Text: c.config, Mode: 0o600, Exists: true},
				Credentials: store.File{Text: c.credentials, Mode: 0o600, Exists: true},
			}
			var got []string
			for _, f := range Check(snapshot, "") {
				line := string(f.Level) + " " + f.Check + " " + strings.Join(f.Profiles, ",")
				if f.Fixable {
					line += " fixable"
				}
				got = append(got, strings.TrimSpace(line))
			}
			if strings.Join(got, "|") != c.want {
				t.Errorf("got  %s\nwant %s", strings.Join(got, "|"), c.want)
			}
		})
	}
}

func TestIgnoredHeaderAdviceWorks(t *testing.T) {
	for _, header := range []string{"[my team]", "[profile my team]"} {
		snapshot := store.Snapshot{Config: store.File{Text: header + "\n", Mode: 0o600, Exists: true}}
		findings := Check(snapshot, "")
		if len(findings) != 1 || !strings.HasSuffix(findings[0].Hint, `[profile "my team"]`) {
			t.Errorf("%s: %+v", header, findings)
		}
	}
}

func TestPermissions(t *testing.T) {
	const token = "[default]\ncredential_process = tool --token x\n"
	for _, c := range []struct {
		config, want string
	}{{"[default]\nregion = r\n", "credentials"}, {token, "config credentials"}} {
		snapshot := store.Snapshot{
			Config:      store.File{Text: c.config, Mode: 0o644, Exists: true},
			Credentials: store.File{Mode: 0o640, Exists: true},
		}
		var got []string
		for _, f := range Exposed(snapshot, snapshot.Files()) {
			got = append(got, string(f))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
}
