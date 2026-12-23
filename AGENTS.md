# agent-aws-config

Edits `~/.aws/config` and `~/.aws/credentials` as one set of profiles. `CLAUDE.md`
is a symlink to this file. Read
[`design-docs/agent-aws-config-cli.md`](design-docs/agent-aws-config-cli.md) for
what each command does and why.

## Layout

Each package depends only on those above it.

| Path | Responsibility |
|---|---|
| `internal/ini` | Lossless parser and editor. Follows Python's `configparser`, as the AWS CLI does |
| `internal/shell` | Splitting and quoting words, for section names and `credential_process` |
| `internal/profile` | The merged view: precedence, role chains, dependents, account names |
| `internal/secret` | Redaction of anything about to be printed |
| `internal/edit` | Every change, as a pure function from documents to a `Plan` |
| `internal/store` | Reading, diffing, backing up and replacing the files |
| `internal/doctor` | Findings |
| `internal/vault` | Running `aws-vault` |
| `internal/settings` | Account names the person chose |
| `internal/cli` | Commands and rendering |

## Verify

```sh
make build && go vet -tags=integration ./... && make test && make lint
make test-integration   # needs aws and aws-vault; uses throwaway files only
```

## Rules

- **Never run a build with `--apply` against the real `~/.aws`.** Point
  `AWS_CONFIG_FILE` and `AWS_SHARED_CREDENTIALS_FILE` at copies.
- **Nothing prints a secret.** Raw lines go through `secret.Line`, settings through
  `secret.Value`. There is no flag to reveal them.
- **Edits are planned in `internal/edit` and written only by `store.Apply`.**
  Every occurrence is updated in both files, including a losing copy.
- **`doctor --fix` and `sort` never change how a profile resolves.** `sameBehaviour`
  checks this on each run, and fuzz tests cover it.
- **Never add a setting to `[default]` in `config`.** `aws-vault` applies it to every
  profile. Changes have to hold for `aws-vault` as well as the AWS CLI.
- **A `credential_process` that runs `aws-vault` on its own profile needs
  `AWS_CONFIG_FILE=/dev/null`.** Without it, a missing entry starts processes
  without end.
- **Examples in the design doc are tests.** Change the output and the doc together.
- **Examples are synthetic.** Use the "acme" fixture, never a real setup.
- **Command changes update** `internal/cli/usage.go`, `skills/agent-aws-config`,
  the README table and the design doc.
