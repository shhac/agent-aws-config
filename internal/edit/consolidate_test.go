package edit

import "testing"

func TestSameBehaviourNoticesEveryKindOfChange(t *testing.T) {
	const keys = "aws_access_key_id = k\ncredential_process = x\n"
	for _, c := range []struct{ why, config, credentials, newConfig, newCredentials string }{
		{"added or removed", "[profile a]\n", "", "", ""},
		{"every profile", "[default]\n", "[default]\nregion = r\n", "[default]\nregion = r\n", ""},
		{"how changed behaves", "[profile changed]\nregion = r\n", "", "[profile changed]\nregion = q\n", ""},
		{"how lost behaves", "[profile lost]\nregion = r\n", "", "[profile lost]\n", ""},
		{"how moved behaves", "[profile moved]\n", "[moved]\n" + keys, "[profile moved]\n" + keys, ""},
	} {
		refused(t, sameBehaviour(files(c.config, c.credentials), files(c.newConfig, c.newCredentials)), c.why)
	}
}
