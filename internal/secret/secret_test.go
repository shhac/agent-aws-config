package secret

import (
	"strings"
	"testing"
)

func TestLineHidesSecrets(t *testing.T) {
	const s = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	for _, line := range []string{
		"aws_secret_access_key = " + s,
		"AWS_Secret_Access_Key: " + s,
		"# aws_secret_access_key = " + s,
		"; old aws_secret_access_key " + s,
		"aws_session_token=" + s,
		"# was: aws_secret_access_key=" + s,
		"credential_process = tool --token " + s,
		"credential_process = tool --token=short-" + s,
		"credential_process = env API_KEY=" + s + " tool",
		"credential_process = sh -c 'tool --password " + s + "'",
		"github_token = " + s,
		"# old secret: " + s,
		"# " + strings.ReplaceAll(s, "/", ""),
		"aws_security_token = " + s,
		"credential_process = tool " + strings.ReplaceAll(s, "/", ""),
	} {
		got := Line(line)
		if strings.Contains(got, s) || strings.Contains(got, strings.ReplaceAll(s, "/", "")) || !strings.Contains(got, hidden) {
			t.Errorf("%q became %q", line, got)
		}
	}
	if got := Line("note about AKIAIOSFODNN7EXAMPLE here"); strings.Contains(got, "AKIA") {
		t.Errorf("access key ID shown in %q", got)
	}
}

func TestLineLeavesOrdinarySettingsAlone(t *testing.T) {
	for _, line := range []string{
		"[profile dev]",
		"region = eu-west-1",
		"role_arn = arn:aws:iam::111111111111:role/EngineerRole",
		"mfa_serial=arn:aws:iam::999999999999:mfa/example",
		"credential_process = aws configure export-credentials --profile acme-dev-readonly --format process",
		"credential_process = env -u AWS_VAULT AWS_CONFIG_FILE=/dev/null aws-vault export --no-session --format=json acme",
		"# a comment",
		"# about dev: ask before changing",
		"web_identity_token_file = /var/run/secrets/token",
		"credential_process = sh -c 'aws configure export-credentials --profile old --format process'",
		"",
	} {
		if got := Line(line); got != line {
			t.Errorf("%q became %q", line, got)
		}
	}
}
