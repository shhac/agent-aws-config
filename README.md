# agent-aws-config

Manage `~/.aws/config` and `~/.aws/credentials` without hand-editing dozens of
near-identical profiles.

AWS profiles multiply: every account × role × login combination is another
block, repeating the same region, MFA serial and source profile. `agent-aws-config`
understands how those blocks relate, so you can see the whole setup, find what's
wrong with it, and change it in one step.

- **Your AWS files stay the source of truth.** There is no second config to keep
  in sync, and `aws configure` and `aws login` keep working alongside it.
- **Nothing is written until you say so.** Every change is previewed first and
  needs `--apply`, which takes a backup.
- **Secrets are never printed**, in any output format.

## Install

```bash
brew install shhac/tap/agent-aws-config
```

Or take a binary from the
[releases](https://github.com/shhac/agent-aws-config/releases), or build it with
Go 1.26+ and `make build`.

## Quick start

```bash
agent-aws-config grid --format table     # what you have
agent-aws-config doctor --format table   # what's wrong with it
agent-aws-config doctor --fix            # preview the safe fixes
agent-aws-config doctor --fix --apply    # make them
```

## Commands

| Command | What it does |
|---|---|
| `agent-aws-config list` | List profiles, filtered by login, account, role, region or credentials |
| `agent-aws-config show <profile>` | Show a profile's effective settings, which file each came from, and its role chain |
| `agent-aws-config doctor [--fix]` | Find broken chains, plaintext keys, loose permissions, duplicates and unused logins |
| `agent-aws-config grid` | Show which account × role combinations have a profile |
| `agent-aws-config grid add` | Add a role across several accounts at once |
| `agent-aws-config sort` | Put `default` first, then the rest alphabetically |
| `agent-aws-config rename <old> <new>` | Rename a profile and everything that refers to it |
| `agent-aws-config rm <profile>` | Remove a profile, refusing to strand its dependents |
| `agent-aws-config login replace <login>` | Move a login and its dependents to a new MFA device |
| `agent-aws-config keys import <login>` | Move plaintext keys into `aws-vault` |
| `agent-aws-config accounts` | List account names, or choose one |

Commands that change something preview it first. Add `--apply` to go ahead.

[`design-docs/agent-aws-config-cli.md`](./design-docs/agent-aws-config-cli.md) has
an example of every command's output, and the reasons behind the design.

## Output

JSON lines, with errors as `{"error", "fixable_by", "hint"}` on stderr.
`--format table` gives tables and diffs instead, and `json` and `yaml` work too.
To get tables whenever you use it yourself:

```bash
alias awsp='agent-aws-config --format table'
```

## For AI agents

[`skills/agent-aws-config`](./skills/agent-aws-config/SKILL.md) is a skill that
gets an agent started. `agent-aws-config usage` prints a short reference.

```bash
npx skills add shhac/agent-skills --skill agent-aws-config --global
```

## License

[PolyForm Perimeter License 1.0.0](./LICENCE.md).
