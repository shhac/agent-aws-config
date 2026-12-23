package cli

import (
	"fmt"
	"strings"

	libcli "github.com/shhac/lib-agent-cli/cli"
	"github.com/spf13/cobra"
)

const usageText = `agent-aws-config — manage AWS profiles in ~/.aws/config and ~/.aws/credentials

READ:
  list                                        Profiles, with account, role and credential source
    [--login L] [--account A,B] [--role R] [--region R] [--credentials static-keys]
  show <profile>                              Effective settings, which file each is from, role chain
  doctor                                      Problems and notes; exits 1 if any is an ERROR
  grid [--login L] [--role R] [--account A,B] Which login, role and account combinations have a profile
  accounts                                    Account IDs and names

CHANGE (each previews first; add --apply to write):
  doctor --fix                                Fixes that don't change how any profile behaves
  grid add --role R --account A,B --login L [--name PATTERN] [--region R]
  sort                                        default first, then alphabetical; changes only the order
  rename <old> <new>                          Also updates source_profile and credential_process
  rm <profile> [--cascade | --repoint L]      Refuses if other profiles depend on it
  login replace <login> --mfa-serial S [--from S]
  keys import <login> [--replace]             Move plaintext keys into aws-vault

SETTINGS (written straight away; doesn't touch the AWS files):
  accounts name <account> <name> | --clear

WORDS: a login is a profile that others name as source_profile. It supplies their
  credentials and nothing else, so each profile needs its own region and
  mfa_serial. Accounts can be given by name or 12-digit ID.

FILTERS: commas mean "or", and different flags must all match. A value that no
  profile has is an error that lists the valid ones.

OUTPUT: one JSON record per line. Override with --format json|yaml, or table for
  people. Errors are {"error", "fixable_by", "hint"} on stderr,
  exit code 1.

SAFETY: secrets are always [REDACTED], with no flag to show them. --apply backs up
  both files first. Everything works offline, so nothing here proves that a role
  exists or that you may assume it.

FILES: AWS_CONFIG_FILE and AWS_SHARED_CREDENTIALS_FILE are respected.`

func (a *App) usageCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "usage",
		Short: "Print concise documentation (LLM-optimized)",
		Args:  cobra.NoArgs,
		Run:   func(*cobra.Command, []string) { _, _ = fmt.Fprintln(a.Out, strings.TrimSpace(usageText)) },
	}
}

func unknownSubcommand(cmd *cobra.Command) {
	libcli.HandleUnknownCommand(cmd, "run '"+appName+" "+cmd.Name()+" --help'")
}
