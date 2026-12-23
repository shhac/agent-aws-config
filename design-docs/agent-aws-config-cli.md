# The agent-aws-config CLI

What `agent-aws-config` does, what each command prints, and the decisions behind it.

Every example uses an invented company, "acme". The account IDs, MFA serials
and keys are not real.

## The problem

A profile is one point in a grid of **account × role × login**. The AWS files
have no notion of that grid, so each point is written out by hand:

- Adding a role to four accounts means four near-identical blocks.
- Replacing a phone means editing `mfa_serial` in every block that used it.
- Renaming a profile silently breaks each `source_profile` that named it.
- The same profile can sit in both files, where `credentials` quietly wins.

## Approach

`agent-aws-config` is an editor that understands profiles. It reads the two files, works
out the grid, and edits the files in place.

Two alternatives were rejected:

- **A generator** that writes the files from a declared grid. `aws login` and
  `aws configure` also write to `config`, so the two would overwrite each other.
- **A profile switcher.** `aws-vault` already does that, and switching doesn't
  tidy anything.

## Example setup

The examples share this setup, which is also the test fixture:

- Two logins with static keys: `acme`, and `acme-backup` with its own MFA device.
- Three accounts: dev, staging and prod.
- Three roles: `EngineerRole`, `AdminRole` and `ReadOnlyRole`.

## Commands

### `list`

```
$ agent-aws-config list
PROFILE           ACCOUNT  ROLE          CREDENTIALS         MFA  REGION
default           dev      EngineerRole  via acme            yes  eu-west-1
acme              -        -             static keys         yes  eu-west-1
acme-backup       -        -             static keys         yes  eu-west-1
acme-dev          dev      EngineerRole  via acme            yes  eu-west-1
acme-dev-admin    dev      AdminRole     via acme            yes  eu-west-1
acme-dev-ro       dev      ReadOnlyRole  via acme            yes  eu-west-1
acme-staging      staging  EngineerRole  via acme            yes  eu-west-1
acme-staging-ro   staging  ReadOnlyRole  via acme            yes  eu-west-1
acme-prod         prod     EngineerRole  via acme            yes  eu-west-1
acme-prod-backup  prod     EngineerRole  via acme-backup     yes  eu-west-1
reports           -        -             credential process  -    eu-west-1
```

`--login`, `--account` and `--role` filter the list.

### `show`

```
$ agent-aws-config show acme-prod
region          eu-west-1                                    config
role_arn        arn:aws:iam::333333333333:role/EngineerRole  credentials (also in config, same)
source_profile  acme                                         credentials (also in config, same)
mfa_serial      arn:aws:iam::999999999999:mfa/example        credentials (also in config, same)

chain    acme (static keys) → MFA → EngineerRole in prod
used by  nothing
```

When the two files disagree, the losing value is shown as well. Keys and session
tokens print as `[REDACTED]`.

### `doctor`

```
$ agent-aws-config doctor
ERROR  credentials can be read by other users (mode 0644, expected 0600)  fixable
WARN   plaintext keys: acme, acme-backup                                  see: agent-aws-config keys import
WARN   repeated in both files, with the same values: acme-prod            fixable
WARN   settings that belong in config are only in credentials: default    fixable

1 error, 3 warnings. Preview fixes with: agent-aws-config doctor --fix
```

| Level | Checks |
|---|---|
| ERROR | A repeated section or key, which makes the AWS CLI reject the whole file |
| ERROR | `credentials` readable by other users |
| ERROR | A `source_profile` that doesn't exist, or a loop |
| ERROR | A role with nowhere to get credentials from, or two conflicting places |
| WARN | Plaintext keys |
| WARN | Settings repeated in both files, with the same or different values |
| WARN | Settings that belong in `config` but are only in `credentials` |
| WARN | Sections the AWS CLI ignores, such as `[dev]` in `config` instead of `[profile dev]` |
| WARN | An MFA device that differs from the login's |
| WARN | A trailing `# comment`, which the AWS CLI reads as part of the value |
| INFO | A profile that names itself as `source_profile`, or a login with no credentials in either file |

`doctor` exits 1 when there is an ERROR.

**`--fix` never changes how a profile behaves.** It moves settings to where they
belong and tightens permissions. If the files disagree, only you know which
value was meant, so it reports that and leaves both alone.

### `grid`

```
$ agent-aws-config grid
                dev  staging  prod
acme
  EngineerRole   ✓      ✓      ✓
  AdminRole      ✓      ·      ·
  ReadOnlyRole   ✓      ✓      ·
acme-backup
  EngineerRole   ·      ·      ✓
```

A `·` means there is no profile for that combination, not that AWS would deny it.

### `grid add`

```
$ agent-aws-config grid add --role ReadOnlyRole --accounts prod --login acme
~/.aws/config
+ [profile acme-prod-ro]
+ region = eu-west-1
+ role_arn = arn:aws:iam::333333333333:role/ReadOnlyRole
+ source_profile = acme
+ mfa_serial = arn:aws:iam::999999999999:mfa/example

1 profile to add: acme-prod-ro
Nothing written. Run again with --apply to make this change.
```

The new name comes from a profile with the same role and login in another
account: `acme-staging-ro` gives `acme-prod-ro`. With no such profile to copy,
pass a pattern such as `--name 'acme-{account}-audit'`. Guessing further than
that would produce names you'd only have to fix.

Combinations that already have a profile are skipped.

### `rename`

```
$ agent-aws-config rename acme-dev-ro acme-dev-readonly
~/.aws/config
- [profile acme-dev-ro]
+ [profile acme-dev-readonly]
  [profile reports]
- credential_process = aws configure export-credentials --profile acme-dev-ro --format process
+ credential_process = aws configure export-credentials --profile acme-dev-readonly --format process

1 profile to rename, 1 reference to update
Nothing written. Run again with --apply to make this change.
```

References are `source_profile`, and `--profile` inside `credential_process`.
Shell aliases, Terraform and other tools' configs are out of scope.

### `rm`

```
$ agent-aws-config rm acme-backup
error: 1 profile depends on acme-backup: acme-prod-backup
hint: --cascade removes it too; --repoint <login> moves it to another login
```

`--repoint` also switches `mfa_serial` to the new login's device, because an MFA
device belongs to one login.

### `login replace`

```
$ agent-aws-config login replace acme \
    --mfa-serial arn:aws:iam::999999999999:mfa/new-phone --apply
updated mfa_serial on 8 profiles: acme and 7 that depend on it
backup: ~/.local/state/agent-aws-config/backups/20260102T150405Z
```

If the profiles involved use more than one MFA device, `--from` says which to
replace.

### `keys import`

```
$ agent-aws-config keys import acme
~/.aws/config
  [profile acme]
+ credential_process = aws-vault export --no-session --format=json acme

~/.aws/credentials
- [acme]
- aws_access_key_id = [REDACTED]
- aws_secret_access_key = [REDACTED]

1 key pair to move into aws-vault: acme
Nothing written. Run again with --apply to make this change.
```

`credential_process` lets plain `aws --profile acme-dev` keep working, because
the AWS CLI asks `aws-vault` for the keys.

With `--apply`, the order is: store the keys, read them back, compare them with
the originals, and only then edit the files. `aws-vault add` replaces an existing
entry without asking, so `agent-aws-config` refuses if one is there, unless `--replace` is
given. It also blanks those keys in its own earlier backups.

### `accounts`

```
$ agent-aws-config accounts
ACCOUNT       NAME     FROM           PROFILES
111111111111  dev      profile names  4
222222222222  staging  profile names  2
333333333333  prod     profile names  2

$ agent-aws-config accounts name 333333333333 production
```

The AWS files hold only account IDs. A name is inferred from the word that an
account's profiles share and other accounts' profiles don't. `accounts name`
overrides it, stored in `~/.config/agent-aws-config/config.json`.

## Safe writes

Without `--apply`, a changing command prints a diff and stops. With it:

1. Stop if either file changed since it was read.
2. Copy both files to `~/.local/state/agent-aws-config/backups/<time>/`, readable only by you.
3. Write a temporary file beside the original and rename it into place. A
   symlinked file, as dotfile managers create, stays a symlink.

`config` is written before `credentials`, so a setting moving between them is
briefly in both files and never in neither. If the second write fails, the first
is undone.

Everything not being changed is kept byte for byte: comments, blank lines,
ordering, spacing, nested settings, and sections `agent-aws-config` doesn't know about.
That is why it has its own small parser instead of a general INI library.

## Output

At a terminal, tables and diffs. When the output is piped or captured, JSON lines
like the rest of the `agent-*` family, with errors in the
`{error, fixable_by, hint}` shape. `--format table`, `json`, `jsonl` or `yaml`
overrides either.

There is no `--expose` flag. Someone who needs the raw keys can open the file.

## AWS behaviour this relies on

Checked against AWS CLI v2 and `aws-vault` 7.19 using synthetic files:

- **`credentials` wins per setting, not per profile.** A profile in both files is
  a merge of the two, for any setting, not only keys.
- **A repeated section makes the AWS CLI reject the whole file.**
- **`[dev]` in `config` is not found.** It must be `[profile dev]`, except
  `default`. In `credentials` it's the reverse.
- **Trailing comments aren't stripped.** `region = eu-west-1 # main` sets the
  region to `eu-west-1 # main`.
- **`aws-vault export` works as a `credential_process`** from the same profile
  whose keys it holds.

## Building blocks

| Piece | Used for |
|---|---|
| `lib-agent-cli` | Root command, shared flags, XDG paths, the settings file |
| `lib-agent-output` | Structured output, errors and redaction |
| `aws-vault` | Holding keys. Needed only for `keys import` |

## Not planned for the first version

- **An MCP server.** This edits credentials for one person at a terminal.
- **A terminal UI.** The grid would suit one, but the commands come first.
- **Calling AWS.** Everything works offline, so `agent-aws-config` can't tell you whether a
  role exists or whether you may assume it.
