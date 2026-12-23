//go:build integration

package cli

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shhac/agent-aws-config/internal/profile"
	"github.com/shhac/agent-aws-config/internal/vault"
)

// These run the real aws and aws-vault against throwaway files, to check that
// this tool reads the files the way they do. Nothing contacts AWS.

const awkward = `
# awkward but valid
[profile "two words"]
region: us-east-1
[profile   spaced]
  REGION = us-east-2
  output = json
[profile nested]
s3 =
  max_concurrent_requests = 20

  addressing_style = path
region = us-west-1
[profile trailing] # note
region = us-west-2 # note
[profile absorbed]
region = eu-west-2
  output = json
[hidden]
region = eu-west-3
[profile twice]
region = first
output = json
[profile "twice"]
region = second
`

func (s *sandbox) useRealTools() {
	s.t.Helper()
	for _, tool := range []string{"aws", "aws-vault"} {
		if _, err := exec.LookPath(tool); err != nil {
			s.t.Skipf("%s is not installed", tool)
		}
	}
	for name, value := range map[string]string{
		"HOME": s.home, "AWS_CONFIG_FILE": s.path("config"), "AWS_SHARED_CREDENTIALS_FILE": s.path("credentials"),
		"AWS_EC2_METADATA_DISABLED": "true", "AWS_ENDPOINT_URL": "http://127.0.0.1:9", "AWS_MAX_ATTEMPTS": "1",
		"AWS_VAULT_BACKEND": "file", "AWS_VAULT_FILE_DIR": filepath.Join(s.home, "vault"), "AWS_VAULT_FILE_PASSPHRASE": "test",
	} {
		s.t.Setenv(name, value)
	}
}

func aws(t *testing.T, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "aws", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func TestProfilesResolveAsTheAWSCLIResolvesThem(t *testing.T) {
	s := newSandbox(t)
	s.useRealTools()
	s.write("config", s.read("config")+awkward)
	compareWithTheAWSCLI(t, s)
}

func TestSortedProfilesResolveAsTheAWSCLIResolvesThem(t *testing.T) {
	s := newSandbox(t)
	s.useRealTools()
	s.mustRun("sort", "--apply")
	compareWithTheAWSCLI(t, s)
}

func compareWithTheAWSCLI(t *testing.T, s *sandbox) {
	t.Helper()
	v, err := s.app().load()
	if err != nil {
		t.Fatal(err)
	}
	listed, err := aws(t, "configure", "list-profiles")
	if err != nil {
		t.Fatal(listed)
	}
	theirs, ours := strings.Split(listed, "\n"), profile.Names(v.set.All())
	slices.Sort(theirs)
	slices.Sort(ours)
	if !slices.Equal(theirs, ours) {
		t.Fatalf("aws lists %q, we list %q", theirs, ours)
	}
	t.Run("settings", func(t *testing.T) {
		for _, p := range v.set.All() {
			for _, key := range []string{"region", "role_arn", "mfa_serial", "output"} {
				t.Run(p.Name+"/"+key, func(t *testing.T) {
					t.Parallel()
					got, _ := aws(t, "configure", "get", key, "--profile", p.Name)
					value, _ := p.Lookup(key)
					if got != value.Text() {
						t.Errorf("aws says %q, we say %q", got, value.Text())
					}
				})
			}
		}
	})
}

func TestImportedKeysStillReachTheAWSCLI(t *testing.T) {
	s := newSandbox(t)
	s.useRealTools()
	real := func(args ...string) {
		t.Helper()
		app := s.app()
		app.Vault = vault.New()
		if code := app.Run(args); code != 0 {
			t.Fatalf("%v: %s", args, s.err.String())
		}
	}
	real("keys", "import", "acme", "--apply")
	s.write("credentials", s.read("credentials")+"\n[acme]\naws_access_key_id = AKIAEXAMPLEACME00001\naws_secret_access_key = "+acmeSecret+"\n")
	config := strings.Split(s.read("config"), "\n")
	s.write("config", strings.Join(slices.DeleteFunc(config, func(l string) bool { return strings.Contains(l, "aws-vault") }), "\n"))
	real("keys", "import", "acme", "--apply")
	if !strings.Contains(s.out.String(), "already held these keys") {
		t.Errorf("a repeat import should notice: %s", s.out.String())
	}

	exported := func(name string) (id, secret string) {
		out, err := aws(t, "configure", "export-credentials", "--profile", name, "--format", "process")
		if err != nil {
			t.Fatalf("%s: %s", name, out)
		}
		var keys struct{ AccessKeyID, SecretAccessKey string }
		if err := json.Unmarshal([]byte(out), &keys); err != nil {
			t.Fatal(err)
		}
		return keys.AccessKeyID, keys.SecretAccessKey
	}
	if id, secret := exported("acme"); id != "AKIAEXAMPLEACME00001" || secret != acmeSecret {
		t.Errorf("aws got %s and a secret that matches: %v", id, secret == acmeSecret)
	}
	t.Setenv("AWS_VAULT", "acme")
	if id, _ := exported("acme"); id != "AKIAEXAMPLEACME00001" {
		t.Error("fails inside an aws-vault shell")
	}
	real("rename", "acme", "acme-main", "--apply")
	if id, _ := exported("acme-main"); id != "AKIAEXAMPLEACME00001" {
		t.Error("renaming the login lost its stored keys")
	}
	if out, _ := aws(t, "sts", "get-caller-identity", "--profile", "acme-prod"); !strings.Contains(out, "Enter MFA code") {
		t.Errorf("a role profile should find its keys and get as far as asking for MFA: %s", out)
	}
}

// aws-vault reads only config, and applies its [default] to every profile.
func TestTidyingDoesNotChangeWhatAWSVaultDoes(t *testing.T) {
	s := newSandbox(t)
	s.useRealTools()
	process := func(id string) string {
		return `credential_process = echo '{"Version":1,"AccessKeyId":"` + id + `","SecretAccessKey":"s","SessionToken":"t","Expiration":"2099-01-01T00:00:00Z"}'` + "\n"
	}
	s.write("config", "[default]\nregion = r\nsource_profile = login\n[profile login]\n[profile other]\nregion = r\n"+
		"[profile self]\nsource_profile = self\n"+process("AKIASELF")+"[profile noself]\n"+process("AKIANOSELF"))
	s.write("credentials", "[default]\nrole_arn = arn:aws:iam::111111111111:role/R\nmfa_serial = m\nsource_profile = login\n")
	vaulted := vault.New()
	for _, name := range []string{"login", "other"} {
		if _, err := vaulted.Run(context.Background(), []string{"AWS_ACCESS_KEY_ID=AKIA" + strings.ToUpper(name), "AWS_SECRET_ACCESS_KEY=s"}, "add", "--env", name); err != nil {
			t.Fatal(err)
		}
	}
	used := func() string {
		var out []string
		for _, name := range []string{"login", "other", "self", "noself"} {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			text, err := exec.CommandContext(ctx, "aws-vault", "export", "--no-session", "--format=json", "--mfa-token=000000", name).Output()
			cancel()
			var keys struct{ AccessKeyID string }
			_ = json.Unmarshal(text, &keys)
			if err != nil {
				keys.AccessKeyID = "failed"
			}
			out = append(out, name+"="+keys.AccessKeyID)
		}
		return strings.Join(out, " ")
	}
	const want = "login=AKIALOGIN other=AKIAOTHER self=AKIASELF noself=AKIALOGIN"
	if got := used(); got != want {
		t.Fatalf("aws-vault doesn't work as documented: %s", got)
	}
	for _, change := range [][]string{{"doctor", "--fix", "--apply"}, {"sort", "--apply"}} {
		s.mustRun(change...)
		if got := used(); got != want {
			t.Errorf("after %s aws-vault uses %s", change[0], got)
		}
	}
	if strings.Contains(s.read("credentials"), "source_profile") {
		t.Error("--fix did nothing, so this proved nothing")
	}
}
