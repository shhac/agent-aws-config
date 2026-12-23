# agent-aws-config

Manage `~/.aws/config` and `~/.aws/credentials` without hand-editing dozens of
near-identical profiles.

AWS profiles multiply: every account × role × login combination is another
block, repeating the same region, MFA serial and source profile. `agent-aws-config`
understands how those blocks relate, so you can see the whole setup, find what's
wrong with it, and change it in one step.

- **Your AWS files stay the source of truth.** There is no second config to keep
  in sync, and `aws configure` and `aws login` keep working alongside it.
- **Nothing is written until you say so.** Every change prints a diff first and
  needs `--apply`, which takes a backup.
- **Secrets are never printed**, in any output format.

> **Status:** design stage. The commands below are specified in
> [`design-docs/agent-aws-config-cli.md`](./design-docs/agent-aws-config-cli.md) and not built yet.

## Commands

| Command | What it does |
|---|---|
| `agent-aws-config list` | List profiles, filtered by login, account or role |
| `agent-aws-config show <profile>` | Show a profile's effective settings, which file each came from, and its role chain |
| `agent-aws-config doctor [--fix]` | Find duplicates, loose permissions, plaintext keys and broken chains |
| `agent-aws-config grid` | Show which account × role combinations have a profile |
| `agent-aws-config grid add` | Add a role across several accounts at once |
| `agent-aws-config rename <old> <new>` | Rename a profile and everything that refers to it |
| `agent-aws-config rm <profile>` | Remove a profile, refusing to strand its dependents |
| `agent-aws-config login replace <login>` | Move a login and its dependents to a new MFA device |
| `agent-aws-config keys import <login>` | Move plaintext keys into `aws-vault` |
| `agent-aws-config accounts` | List account names, or set one |

## License

[PolyForm Perimeter License 1.0.0](./LICENCE.md).
