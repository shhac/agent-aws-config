# The agent-aws-config CLI

What `agent-aws-config` does, what each command prints, and the decisions behind it.

Examples use `--format table`. The default is [JSON lines](#output).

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

The examples share this setup. It is also the test fixture: a test runs every
example below and compares the output, so they can't drift from the tool.

- Two logins with static keys: `acme`, and `acme-backup` with its own MFA device.
- One browser login, `acme-web`, made by `aws login`.
- `acme-web-prod-vault`, which hands a browser session to tools that can't use one.
  It names itself as `source_profile` for the reason given under `doctor`.
- Three accounts: dev, staging and prod.
- Three roles: `EngineerRole`, `AdminRole` and `ReadOnlyRole`.

## Commands

### `list`

```
$ agent-aws-config list --format table
PROFILE              ACCOUNT  ROLE          CREDENTIALS         MFA  REGION
default              dev      EngineerRole  via acme            yes  eu-west-1
acme                 -        -             static keys         yes  eu-west-1
acme-backup          -        -             static keys         yes  eu-west-1
acme-dev             dev      EngineerRole  via acme            yes  eu-west-1
acme-dev-admin       dev      AdminRole     via acme            yes  eu-west-1
acme-dev-ro          dev      ReadOnlyRole  via acme            yes  eu-west-1
acme-staging         staging  EngineerRole  via acme            yes  eu-west-1
acme-staging-ro      staging  ReadOnlyRole  via acme            yes  eu-west-1
acme-prod            prod     EngineerRole  via acme            yes  eu-west-1
acme-prod-backup     prod     EngineerRole  via acme-backup     yes  eu-west-1
reports              -        -             credential process  -    eu-west-1
acme-web             -        -             aws login           -    eu-west-1
acme-web-prod        prod     ReadOnlyRole  via acme-web        -    eu-west-1
acme-web-prod-vault  -        -             credential process  -    -
```

`--login`, `--account`, `--role`, `--region` and `--credentials` filter the list.
Values separated by commas are alternatives, and different flags must all match:

```
$ agent-aws-config list --account prod,staging --role ReadOnlyRole --format table
PROFILE          ACCOUNT  ROLE          CREDENTIALS   MFA  REGION
acme-staging-ro  staging  ReadOnlyRole  via acme      yes  eu-west-1
acme-web-prod    prod     ReadOnlyRole  via acme-web  -    eu-west-1

$ agent-aws-config list --account prdo --format table
error: no profile matches --account "prdo"
hint: choose from: dev, staging, prod
```

A value that nothing has is an error, because an empty list would hide a typo.
There is no general `--filter`: separate flags show up in `--help` and complete
with real values.

### `show`

```
$ agent-aws-config show acme-prod --format table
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
$ agent-aws-config doctor --format table
ERROR  credentials can be read by other users (mode 0644, expected 0600)  fixable
WARN   plaintext keys: acme, acme-backup                                  see: agent-aws-config keys import
WARN   repeated in both files, with the same values: acme-prod            fixable
INFO   the same role, login and settings: default, acme-dev               fine if you use each name

1 error, 2 warnings, 1 note. Preview fixes with: agent-aws-config doctor --fix
```

| Level | Checks |
|---|---|
| ERROR | A repeated section or key, which makes the AWS CLI reject the whole file |
| ERROR | A file with keys in it that other users can read |
| ERROR | A `source_profile` that doesn't exist, or a loop |
| ERROR | A role with nowhere to get credentials from, or two conflicting places |
| WARN | Plaintext keys |
| WARN | Settings repeated in both files, with the same or different values |
| WARN | Settings that belong in `config` but are only in `credentials` |
| WARN | Sections the AWS CLI ignores, such as `[dev]` in `config` instead of `[profile dev]` |
| WARN | An MFA device that differs from the login's |
| WARN | A trailing `# comment`, or indented lines, which the AWS CLI reads as part of the value above |
| WARN | A `credential_process` that would start itself without end |
| INFO | A `source_profile` with no role, which the AWS CLI ignores, or a login with no credentials in either file |
| INFO | A login that no other profile uses, when others do have a login. `default` is left out |
| INFO | Profiles with the same role, login and settings, apart from `output` |

`doctor` exits 1 when there is an ERROR.

**`--fix` never changes how a profile behaves.** It moves settings to where they
belong and tightens permissions. If the files disagree, only you know which
value was meant, so it reports that and leaves both alone. Keys never move
between files, because the AWS CLI ranks them differently depending on which one
they are in. A setting that holds another kind of secret does move, and `config`
is made private in the same change. The promise is checked on every run: if any
profile would resolve differently, nothing is written.

Nothing is ever added to `[default]` in `config`. `aws-vault` applies what is there
to every profile, so moving `role_arn` into it would make other profiles assume
that role. For the same reason, `keys import default` writes its
`credential_process` to `credentials`.

A profile that names itself as `source_profile` isn't reported. That is how to stop
`aws-vault` using the `source_profile` in `[default]`.

Unused logins and duplicates are notes that `--fix` leaves alone, because a login
can be used directly and a second name can be deliberate.

### `grid`

```
$ agent-aws-config grid --format table
                dev  staging  prod
acme
  EngineerRole   ✓      ✓      ✓
  AdminRole      ✓      ·      ·
  ReadOnlyRole   ✓      ✓      ·
acme-backup
  EngineerRole   ·      ·      ✓
acme-web
  ReadOnlyRole   ·      ·      ✓
```

A `·` means there is no profile for that combination, not that AWS would deny it.

`--login` and `--role` pick rows, and `--account` picks columns. A role with no
profile in the chosen account therefore stays visible as a gap.

### `grid add`

```
$ agent-aws-config grid add --role ReadOnlyRole --account prod --login acme --format table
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

### `sort`

```
$ agent-aws-config sort --format table
~/.aws/config
   1  [default]
   2  [profile acme]
   3  [profile acme-backup]
   4  [profile acme-dev]
   5  [profile acme-dev-admin]
   6  [profile acme-dev-ro]
   7  [profile acme-prod]            was 9
   8  [profile acme-prod-backup]     was 10
   9  [profile acme-staging]         was 7
  10  [profile acme-staging-ro]      was 8
  11  [profile acme-web]             was 12
  12  [profile acme-web-prod]        was 13
  13  [profile acme-web-prod-vault]  was 14
  14  [profile reports]              was 11

~/.aws/credentials
   1  [default]      was 4
   2  [acme]         was 1
   3  [acme-backup]  was 2
   4  [acme-prod]    was 3

2 files to sort: config, credentials
Nothing written. Run again with --apply to make this change.
```

`default` comes first, then the other profiles alphabetically, then sections that
aren't profiles. Only the order changes. It isn't part of `doctor --fix`, because
order is a preference and moving everything would bury the real fixes.

The preview lists the new order, since a diff of moved blocks is unreadable. A
comment directly above a header moves with it. One with a blank line on both sides
stays with the entry above, and a note says so.

Names that go from general to specific group themselves:
`acme-<login>-<account>-<role>` keeps each login's profiles together.

### `rename`

```
$ agent-aws-config rename acme-dev-ro acme-dev-readonly --format table
~/.aws/config
- [profile acme-dev-ro]
+ [profile acme-dev-readonly]
  [profile reports]
- credential_process = aws configure export-credentials --profile acme-dev-ro --format process
+ credential_process = aws configure export-credentials --profile acme-dev-readonly --format process

1 profile to rename, 1 reference to update
Nothing written. Run again with --apply to make this change.
```

References are `source_profile`, and a profile named inside `credential_process`
by `--profile`, `AWS_PROFILE` or an `aws-vault` command. They are updated in both
files, including copies that `credentials` currently overrides. Shell aliases,
Terraform and other tools' configs are out of scope.

A name inside a quoted script, such as `sh -c '... --profile acme-dev'`, can't be
updated safely. `rename` and `rm` name those profiles in a note, so you can check
them.

### `rm`

```
$ agent-aws-config rm acme-backup --format table
error: 1 profile depends on acme-backup: acme-prod-backup
hint: --cascade removes it too; --repoint <login> moves it to another login
```

`--repoint` also switches `mfa_serial` to the new login's device, because an MFA
device belongs to one login. If the new login has none on record, the setting is
dropped and the preview says so.

Only profiles that really get credentials through the removed one count as
dependents, so `--cascade` never deletes one that merely mentions it. A mention
with no effect, such as a `source_profile` the other file overrides, is dropped
with a note.

### `login replace`

```
$ agent-aws-config login replace acme \
    --mfa-serial arn:aws:iam::999999999999:mfa/new-phone --apply --format table
updated mfa_serial on 8 profiles: acme and 7 that depend on it
backup: ~/.local/state/agent-aws-config/backups/20260102T150405Z
```

If the profiles involved use more than one MFA device, `--from` says which to
replace.

### `keys import`

```
$ agent-aws-config keys import acme --format table
~/.aws/config
  [profile acme]
+ credential_process = env -u AWS_VAULT AWS_CONFIG_FILE=/dev/null aws-vault export --no-session --format=json acme

~/.aws/credentials
- [acme]
- aws_access_key_id = [REDACTED]
- aws_secret_access_key = [REDACTED]

1 key pair to move into aws-vault: acme
Nothing written. Run again with --apply to make this change.
```

`credential_process` lets plain `aws --profile acme-dev` keep working, because
the AWS CLI asks `aws-vault` for the keys.

The prefix on that command matters:

- `AWS_CONFIG_FILE=/dev/null` stops a runaway. If the stored entry went missing,
  `aws-vault` would otherwise fall back to the profile, whose
  `credential_process` starts `aws-vault` again, without end.
- `env -u AWS_VAULT` lets it work inside an `aws-vault exec` shell, where
  `aws-vault` otherwise refuses to run.

With `--apply`, the order is: store the keys, read them back, compare them with
the originals, and only then edit the files. The keys are left out of the new
backup and blanked in earlier ones.

`aws-vault add` replaces an existing entry without asking. If different keys are
already stored, they may be the only copy of the live ones, so the import stops.
`--replace` continues, after saving the old ones in `aws-vault` under a new name.

Some profiles can't be imported, and are refused with the reason: temporary keys
with a session token, a profile with both keys and a role, one with a second source
of credentials, or a name that would need quoting inside `credential_process`.

### `accounts`

```
$ agent-aws-config accounts --format table
ACCOUNT       NAME     FROM           PROFILES
111111111111  dev      profile names  4
222222222222  staging  profile names  2
333333333333  prod     profile names  3

$ agent-aws-config accounts name 333333333333 production --format table
333333333333 is now called production
```

The AWS files hold only account IDs. A name is inferred from the word that an
account's profiles share and other accounts' profiles don't. `accounts name`
overrides it, stored in `~/.config/agent-aws-config/config.json`.

A name can be chosen before any profile uses the account, and `grid add` then
accepts it. It can't be one that another account has, or look like an account ID,
since either could send a change to the wrong account.

## Safe writes

Without `--apply`, a changing command prints a preview and stops. With it:

1. Stop if either file changed since it was read.
2. Copy both files to `~/.local/state/agent-aws-config/backups/<time>/`, readable only by you.
3. Write a temporary file beside the original and rename it into place. A
   symlinked file, as dotfile managers create, stays a symlink.

`config` is written before `credentials`, so a setting moving out of
`credentials` is briefly in both files and never in neither. If the second write
fails, the first is undone, unless something else has changed the file since.

Two files can't be replaced in one step, so a crash between them can leave them
out of step. The backup carries an `UNFINISHED` marker until both are written.
If one is found later, `doctor` reports it and no change is applied until it has
been dealt with.

Nothing is edited when what the file says and what AWS reads could differ: a file
the AWS CLI rejects, two sections for the same profile, or a `[DEFAULT]` section,
which applies to every profile.

Everything not being changed is kept byte for byte: comments, blank lines,
ordering, spacing, nested settings, and sections `agent-aws-config` doesn't know about.
That is why it has its own small parser instead of a general INI library.

## Output

JSON lines, like the rest of the `agent-*` family, with errors in the
`{error, fixable_by, hint}` shape. It's the same at a terminal as in a pipe, so
what you see is what a script or agent gets. `--format json` and `yaml` are also
available.

`--format table` is for reading: tables, diffs and plain-text errors, as in the
examples here.

There is no `--expose` flag. Someone who needs the raw keys can open the file.
Diffs also hide keys in comments, settings named like secrets, and arguments to
`credential_process` that look like them. Unclear cases are hidden, so a comment
can occasionally be redacted when it held nothing private.

## AWS behaviour this relies on

Checked against AWS CLI v2 and `aws-vault` 7.19 using synthetic files:

- **`credentials` wins per setting, not per profile.** A profile in both files is
  a merge of the two, for any setting, not only keys.
- **A carriage return by itself ends a line.**
- **A repeated section makes the AWS CLI reject the whole file.**
- **`[dev]` in `config` is not found.** It must be `[profile dev]`, except
  `default`. In `credentials` it's the reverse.
- **Trailing comments aren't stripped.** `region = eu-west-1 # main` sets the
  region to `eu-west-1 # main`.
- **A second section for the same profile replaces the first entirely.**
  `[profile dev]` and `[profile "dev"]` are the same profile, and so are
  `[default]` and `[profile default]`.
- **`aws-vault` reads only `config`, and `[default]` there applies to every
  profile.** A profile without its own `role_arn` or `source_profile` gets the
  default's. The AWS CLI has no such inheritance.
- **`source_profile` supplies credentials and nothing else.** The AWS CLI doesn't
  take `region` or `mfa_serial` from it, so each profile needs its own.
- **Order doesn't matter.** Both tools read the whole file and look profiles up by
  name, so a login can come after the profiles that use it.
- **`web_identity_token_file` beats `source_profile`** when a role has both.
- **A role can name its own profile as `source_profile` only if that profile holds
  access keys.** Otherwise the AWS CLI reports a loop.
- **`aws login` writes to `[default]`** unless `--profile` or `AWS_PROFILE` names
  another profile.
- **Indentation has meaning.** A line indented further than the setting above it
  is part of that setting, even if it looks like a section header.
- **`region: eu-west-1` and `REGION = eu-west-1` both work.**
- **`aws-vault export` works as a `credential_process`** from the same profile
  whose keys it holds, with the prefix described under `keys import`.

## For agents

[`skills/agent-aws-config`](../skills/agent-aws-config/SKILL.md) teaches an agent
the commands and, more importantly, when to stop: previews are safe to run
freely, and `--apply` is for after the person has agreed to the diff.
`agent-aws-config usage` prints a shorter reference.

## Building blocks

| Piece | Used for |
|---|---|
| `lib-agent-cli` | Root command, shared flags, XDG paths, the settings file |
| `lib-agent-output` | Structured output, errors and redaction |
| `aws-vault` | Holding keys. Needed only for `keys import` |

## Not planned

- **An MCP server.** An agent with a shell can use the CLI and the skill.
- **A terminal UI.** The grid would suit one, but the commands come first.
- **Making profiles self-contained.** Each would need its own copy of the login's
  access keys, and a browser login has none to copy.
- **Factoring shared settings into parent profiles.** The AWS CLI has no way to
  inherit them. Chaining through another role would also limit sessions to an hour.
- **Calling AWS.** Everything works offline, so `agent-aws-config` can't tell you whether a
  role exists or whether you may assume it.
