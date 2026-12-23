package edit

import (
	"strings"
	"testing"

	"github.com/shhac/agent-aws-config/internal/ini"
	"github.com/shhac/agent-aws-config/internal/profile"
)

func files(config, credentials string) profile.Files {
	return profile.Files{Config: ini.Parse(config), Credentials: ini.Parse(credentials)}
}

func check(t *testing.T, plan Plan, err error, config, credentials string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.Files.Config.String(); got != config {
		t.Errorf("config\n--- got\n%s\n--- want\n%s", got, config)
	}
	if got := plan.Files.Credentials.String(); got != credentials {
		t.Errorf("credentials\n--- got\n%s\n--- want\n%s", got, credentials)
	}
}

func refused(t *testing.T, err error, why string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), why) {
		t.Errorf("got error %v, want one containing %q", err, why)
	}
}

const role = "role_arn = arn:aws:iam::111111111111:role/R\n"

func TestRenameUpdatesLosingCopiesToo(t *testing.T) {
	plan, err := Rename(files(
		"[profile old]\nregion = r\n[profile x]\n"+role+"source_profile = old\n",
		"[old]\naws_access_key_id = k\n[x]\nsource_profile=old\n"), "old", "new")
	check(t, plan, err,
		"[profile new]\nregion = r\n[profile x]\n"+role+"source_profile = new\n",
		"[new]\naws_access_key_id = k\n[x]\nsource_profile=new\n")
}

func TestRenameInsideCredentialProcess(t *testing.T) {
	cases := map[string]string{
		"aws x --profile old --y":                            "aws x --profile new --y",
		"aws x --profile=old":                                "aws x --profile=new",
		"env AWS_PROFILE=old tool":                           "env AWS_PROFILE=new tool",
		"aws-vault export --format json old":                 "aws-vault export --format json new",
		"/opt/bin/aws-vault exec -d 1h old -- cmd old":       "/opt/bin/aws-vault exec -d 1h new -- cmd old",
		"env AWS_CONFIG_FILE=/dev/null aws-vault export old": "env AWS_CONFIG_FILE=/dev/null aws-vault export old",
		`tool "--profile" "old" 'a  b'`:                      `tool "--profile" new 'a  b'`,
	}
	for before, after := range cases {
		plan, err := Rename(files("[profile old]\n[profile x]\ncredential_process = "+before+"\n", ""), "old", "new")
		check(t, plan, err, "[profile new]\n[profile x]\ncredential_process = "+after+"\n", "")
	}
}

func TestRenameKeepsAVaultEntryNamedAfterItsOwnProfile(t *testing.T) {
	plan, err := Rename(files("[profile old]\ncredential_process = aws-vault export old\n", ""), "old", "new")
	check(t, plan, err, "[profile new]\ncredential_process = aws-vault export old\n", "")
	if len(plan.Notes) != 1 {
		t.Errorf("notes %q", plan.Notes)
	}
}

func TestRenameDefaultAndNames(t *testing.T) {
	plan, err := Rename(files("[default]\nregion = r\n", ""), "default", "a b")
	check(t, plan, err, "[profile \"a b\"]\nregion = r\n", "")
	plan, err = Rename(plan.Files, "a b", "default")
	check(t, plan, err, "[default]\nregion = r\n", "")
	_, err = Rename(files("[default]\n[profile x]\n", ""), "default", "x")
	refused(t, err, "already a profile")
	_, err = Rename(files("[default]\n", ""), "default", "x]")
	refused(t, err, "can't be used")
	for _, name := range []string{"DEFAULT", "profile x", "", " x"} {
		_, err = Rename(files("[default]\n", ""), "default", name)
		refused(t, err, "can't be used")
	}
	_, err = Rename(files("[dev]\n", ""), "dev", "x")
	refused(t, err, "header hides it")
}

func TestRemoveCascadeIsTransitive(t *testing.T) {
	source := files("[profile a]\n[profile b]\n"+role+"source_profile = a\n[profile c]\n"+role+"source_profile = b\n[profile d]\ncredential_process = aws x --profile c\n[profile z]\n", "")
	_, err := Remove(source, "a", RemoveOptions{})
	refused(t, err, "3 profiles depend on a: b, c, d")
	plan, err := Remove(source, "a", RemoveOptions{Cascade: true})
	check(t, plan, err, "[profile z]\n", "")
}

func TestRepointSwitchesMFA(t *testing.T) {
	source := "[profile a]\n[profile b]\nmfa_serial = mb\n[profile c]\n" + role + "source_profile = a\nmfa_serial = other\n[profile d]\n" + role + "source_profile = a\n"
	plan, err := Remove(files(source, "[c]\nmfa_serial = stale\n"), "a", RemoveOptions{Repoint: "b"})
	check(t, plan, err,
		"[profile b]\nmfa_serial = mb\n[profile c]\n"+role+"source_profile = b\nmfa_serial = mb\n[profile d]\n"+role+"source_profile = b\nmfa_serial = mb\n",
		"[c]\nmfa_serial = mb\n")
	_, err = Remove(files(source, ""), "a", RemoveOptions{Repoint: "c"})
	refused(t, err, "depends on a")
	plan, err = Remove(files("[profile a]\n[profile b]\n[profile c]\n"+role+"source_profile = a\nmfa_serial = m\n", ""), "a", RemoveOptions{Repoint: "b"})
	check(t, plan, err, "[profile b]\n[profile c]\n"+role+"source_profile = b\n", "")
	if len(plan.Notes) != 1 {
		t.Errorf("dropping mfa_serial should be noted, got %q", plan.Notes)
	}
}

func TestReplaceMFANeedsToKnowWhich(t *testing.T) {
	source := files("[profile a]\nmfa_serial = one\n[profile b]\n"+role+"source_profile = a\nmfa_serial = two\n", "[b]\nmfa_serial = one\n")
	_, err := ReplaceMFA(source, "a", "new", "")
	refused(t, err, "2 MFA devices: one, two")
	plan, err := ReplaceMFA(source, "a", "new", "one")
	check(t, plan, err, "[profile a]\nmfa_serial = new\n[profile b]\n"+role+"source_profile = a\nmfa_serial = two\n", "[b]\nmfa_serial = new\n")
	_, err = ReplaceMFA(source, "a", "new", "three")
	refused(t, err, "not used")
	_, err = ReplaceMFA(files("[profile a]\n", ""), "a", "new", "")
	refused(t, err, "uses MFA")
}

func TestConsolidate(t *testing.T) {
	plan, err := Consolidate(files(
		"[profile same]\nregion = r\n[profile differ]\nregion = r1\n",
		"[same]\nregion = r\n\n[differ]\nregion = r2\noutput = json\n\n[only]\naws_access_key_id = k\naws_secret_access_key = s\ns3 =\n  x = 1\n\n# kept\n[noted]\n# why\nregion = r\n"))
	check(t, plan, err,
		"[profile same]\nregion = r\n[profile differ]\nregion = r1\noutput = json\n\n[profile only]\ns3 =\n  x = 1\n\n[profile noted]\nregion = r\n",
		"[differ]\nregion = r2\n\n[only]\naws_access_key_id = k\naws_secret_access_key = s\n\n# kept\n[noted]\n# why\n")
}

func FuzzConsolidateNeverChangesBehaviour(f *testing.F) {
	f.Add("[default]\nregion = r\n[profile a]\ns3 =\n x = 1\n", "[a]\nregion = q\naws_access_key_id = k\n[default]\nrole_arn = x\n")
	f.Fuzz(func(t *testing.T, config, credentials string) {
		before := files(config, credentials)
		plan, err := Consolidate(before)
		if err != nil {
			if strings.Contains(err.Error(), "internal error") {
				t.Fatalf("%v\nconfig %q\ncredentials %q", err, config, credentials)
			}
			return
		}
		again, err := Consolidate(plan.Files)
		if err != nil || again.Summary != "" {
			t.Fatalf("not settled after one pass: %v %q", err, again.Summary)
		}
	})
}

func TestImportKeys(t *testing.T) {
	const keys = "aws_access_key_id = k\naws_secret_access_key = s\n"
	plan, got, err := ImportKeys(files("[profile a]\nregion = r\n", "[a]\n"+keys+"\n[b]\n"+keys), "a")
	check(t, plan, err, "[profile a]\nregion = r\ncredential_process = "+VaultProcess("a")+"\n", "[b]\n"+keys)
	if got != (Keys{ID: "k", Secret: "s"}) {
		t.Errorf("keys %v", got)
	}
	for why, source := range map[string]profile.Files{
		"no keys":               files("[profile a]\n", ""),
		"half":                  files("", "[a]\naws_access_key_id = k\n"),
		"session token":         files("", "[a]\n"+keys+"aws_session_token = t\n"),
		"both keys and a role":  files("[profile a]\n"+role+"source_profile = a\n", "[a]\n"+keys),
		"another source":        files("[profile a]\ncredential_process = x\n", "[a]\n"+keys),
		"keys are temporary":    files("", "[a]\n"+keys+"aws_security_token = t\n"),
		"source of credentials": files("[profile a]\nlogin_session = x\n", "[a]\n"+keys),
		"different keys":        files("[profile a]\naws_access_key_id = other\n", "[a]\n"+keys),
	} {
		_, _, err := ImportKeys(source, "a")
		refused(t, err, why)
	}
}

const grid = "[profile l]\nregion = r\nmfa_serial = m\n\n[profile x-dev-ro]\nrole_arn = arn:aws-us-gov:iam::111111111111:role/team/Reader\nsource_profile = l\nmfa_serial = m\n\n[profile x-dev]\nrole_arn = arn:aws-us-gov:iam::111111111111:role/Eng\nsource_profile = l\n\n[profile x-prod]\nregion = p\nrole_arn = arn:aws-us-gov:iam::222222222222:role/Eng\nsource_profile = l\n"

func TestAddRole(t *testing.T) {
	plan, err := AddRole(files(grid, ""), nil, AddRoleRequest{Role: "Reader", Accounts: []string{"prod", "dev"}, Login: "l"})
	check(t, plan, err, grid+"\n[profile x-prod-ro]\nregion = p\nrole_arn = arn:aws-us-gov:iam::222222222222:role/team/Reader\nsource_profile = l\nmfa_serial = m\n", "")
	if len(plan.Notes) != 1 {
		t.Errorf("skipping dev should be noted, got %q", plan.Notes)
	}
}

func TestAddRoleNaming(t *testing.T) {
	request := AddRoleRequest{Role: "Audit", Accounts: []string{"prod", "333333333333"}, Login: "l"}
	_, err := AddRole(files(grid, ""), nil, request)
	refused(t, err, "copy a name from")
	request.Name = "{login}-{account}-{role}"
	plan, err := AddRole(files(grid, ""), nil, request)
	if err != nil || !strings.HasSuffix(plan.Summary, "l-prod-Audit, l-333333333333-Audit") {
		t.Errorf("%v %q", err, plan.Summary)
	}
	request.Name = "fixed"
	_, err = AddRole(files(grid, ""), nil, request)
	refused(t, err, "already exists")
	_, err = AddRole(files(grid, ""), nil, AddRoleRequest{Role: "Eng", Accounts: []string{"nope"}, Login: "l"})
	refused(t, err, "no account named nope")
	_, err = AddRole(files(grid, ""), nil, AddRoleRequest{Role: "Eng", Accounts: []string{"prod"}, Login: "l"})
	refused(t, err, "nothing to add")
}

func TestUnsafeFilesAreNotEdited(t *testing.T) {
	for why, source := range map[string]profile.Files{
		"rejects the whole file": files("[default]\n[default]\n", ""),
		"[DEFAULT] applies":      files("[DEFAULT]\nregion = r\n[default]\n", ""),
		"replaces this one":      files("[default]\n[profile default]\n", ""),
		"alter other settings":   files("[profile a]\n [profile z]\nregion = r\n", "[a]\nregion = q\n"),
	} {
		_, err := Consolidate(source)
		if err == nil && why == "alter other settings" {
			t.Errorf("a swallowed section went unnoticed")
			continue
		}
		refused(t, err, why)
	}
}

func TestReferencesInAwkwardCredentialProcesses(t *testing.T) {
	split := "[profile old]\n[profile x]\ncredential_process = aws configure export-credentials\n  --profile old\n"
	plan, err := Rename(files(split, ""), "old", "new")
	check(t, plan, err, "[profile new]\n[profile x]\ncredential_process = aws configure export-credentials --profile new\n", "")
	_, err = Remove(files(split, ""), "old", RemoveOptions{})
	refused(t, err, "1 profile depends on old: x")

	script := files("[profile old]\n[profile x]\ncredential_process = sh -c 'aws x --profile old'\n", "")
	renamed, err := Rename(script, "old", "new")
	if err != nil || len(renamed.Notes) != 2 || !strings.Contains(renamed.Notes[0], "in x mentions old") {
		t.Errorf("rename: %v %q", err, renamed.Notes)
	}
	removed, err := Remove(script, "old", RemoveOptions{})
	if err != nil || len(removed.Notes) != 1 {
		t.Errorf("remove: %v %q", err, removed.Notes)
	}
}

func TestCascadeSparesProfilesThatOnlyMentionTheLogin(t *testing.T) {
	const keys = "aws_access_key_id = k\naws_secret_access_key = s\n"
	plan, err := Remove(files(
		"[default]\nsource_profile = a\n[profile a]\n[profile good]\n[profile prod]\n"+role+"source_profile = a\n[profile uses]\n"+role+"source_profile = a\n",
		"[default]\n"+keys+"[prod]\nsource_profile = good\n"), "a", RemoveOptions{Cascade: true})
	check(t, plan, err,
		"[default]\n[profile good]\n[profile prod]\n"+role,
		"[default]\n"+keys+"[prod]\nsource_profile = good\n")
	if len(plan.Notes) != 2 {
		t.Errorf("notes %q", plan.Notes)
	}
}

func TestRepointInfersTheDevice(t *testing.T) {
	uses := func(name, login, mfa string) string {
		return "[profile " + name + "]\n" + role + "source_profile = " + login + "\n" + mfa
	}
	const m1, m2, old = "mfa_serial = m1\n", "mfa_serial = m2\n", "mfa_serial = old\n"
	base := "[profile b]\n" + uses("b1", "b", m1)
	moving := uses("x", "a", old) + uses("deeper", "x", old)
	plan, err := Remove(files("[profile a]\n"+old+base+moving, ""), "a", RemoveOptions{Repoint: "b"})
	check(t, plan, err, base+uses("x", "b", m1)+uses("deeper", "x", m1), "")

	base += uses("b2", "b", m2)
	plan, err = Remove(files("[profile a]\n"+old+base+moving, ""), "a", RemoveOptions{Repoint: "b"})
	check(t, plan, err, base+uses("x", "b", "")+uses("deeper", "x", ""), "")
	if len(plan.Notes) != 2 {
		t.Errorf("notes %q", plan.Notes)
	}
}

func TestAddRolePartition(t *testing.T) {
	source := files("[profile l]\n[profile x]\n"+role+"source_profile = l\n[profile g]\n[profile gov]\nrole_arn = arn:aws-us-gov:iam::999999999999:role/path/New\nsource_profile = g\n", "")
	for account, want := range map[string]string{
		"111111111111": "arn:aws:iam::111111111111:role/",
		"222222222222": "arn:aws:iam::222222222222:role/",
		"999999999999": "arn:aws-us-gov:iam::999999999999:role/",
	} {
		plan, err := AddRole(source, nil, AddRoleRequest{Role: "New", Accounts: []string{account}, Login: "l", Name: "n"})
		if err != nil || !strings.Contains(plan.Files.Config.String(), "[profile n]\nrole_arn = "+want) {
			t.Errorf("%s: %v\n%s", account, err, plan.Files.Config)
		}
	}
}

func TestNothingIsAddedToConfigsDefault(t *testing.T) {
	const keys = "aws_access_key_id = k\naws_secret_access_key = s\n"
	const config = "[default]\nsource_profile = l\n[profile l]\n[profile m]\nmfa_serial = m\n"
	plan, err := Consolidate(files(config, "[default]\n"+role+"source_profile = l\n"))
	check(t, plan, err, config, "[default]\n"+role)

	plan, _, err = ImportKeys(files("[profile l]\n", "[default]\n"+keys), "default")
	check(t, plan, err, "[profile l]\n", "[default]\ncredential_process = "+VaultProcess("default")+"\n")

	plan, err = Remove(files(config, "[default]\n"+role), "l", RemoveOptions{Repoint: "m"})
	check(t, plan, err, "[default]\nsource_profile = m\n[profile m]\nmfa_serial = m\n", "[default]\n"+role+"mfa_serial = m\n")
}

func TestRemoveDropsOnlyTheLineThatNamesTheProfile(t *testing.T) {
	const keys = "aws_access_key_id = k\naws_secret_access_key = s\n"
	plan, err := Remove(files("[profile a]\n[profile k]\ncredential_process = aws x --profile a\n", "[k]\n"+keys), "a", RemoveOptions{})
	check(t, plan, err, "[profile k]\n", "[k]\n"+keys)
	plan, err = Remove(files("[profile a]\n[profile k]\nsource_profile = a\ncredential_process = aws x --profile other\n", ""), "a", RemoveOptions{})
	check(t, plan, err, "[profile k]\ncredential_process = aws x --profile other\n", "")
}

func TestReplaceMFARefusesAUselessSerial(t *testing.T) {
	before := files("[profile a]\nmfa_serial = one\n", "")
	_, err := ReplaceMFA(before, "a", "new\nregion = x", "")
	refused(t, err, "not an MFA serial")
	_, err = ReplaceMFA(before, "a", "one", "")
	refused(t, err, "already uses")
}

func TestImportRefusesNamesACommandCannotHold(t *testing.T) {
	for _, name := range []string{"a b", "a$b", "it's", `a\b`, `a"b`, "-x"} {
		_, _, err := ImportKeys(files("", "["+name+"]\naws_access_key_id = k\naws_secret_access_key = s\n"), name)
		refused(t, err, "aren't safe")
	}
}

func TestAddRoleUnderstandsANameChosenInAdvance(t *testing.T) {
	const login = "[profile l]\nregion = r\n"
	request := AddRoleRequest{Role: "R", Accounts: []string{"sandbox"}, Login: "l", Name: "x-{account}"}
	plan, err := AddRole(files(login, ""), map[string]string{"111111111111": "sandbox"}, request)
	check(t, plan, err, login+"\n[profile x-sandbox]\nregion = r\n"+role+"source_profile = l\n", "")
	request.Accounts = nil
	_, err = AddRole(files(login, ""), nil, request)
	refused(t, err, "no account was given")
}

func TestImportingDefaultFromConfigLeavesNothingToInherit(t *testing.T) {
	plan, _, err := ImportKeys(files("[default]\nregion = r\naws_access_key_id = k\naws_secret_access_key = s\n", ""), "default")
	check(t, plan, err, "[default]\nregion = r\n", "[default]\ncredential_process = "+VaultProcess("default")+"\n")
}
