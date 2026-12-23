---
name: agent-aws-config
description: |
  Inspect and safely edit AWS profiles in ~/.aws/config and ~/.aws/credentials.
  Use when listing profiles or finding the right one for an account and role,
  explaining where a profile's settings or credentials come from, diagnosing
  profile errors, adding a role across accounts, renaming, removing or sorting
  profiles without breaking what depends on them, switching MFA device, or moving
  plaintext keys into aws-vault. Works offline and never calls AWS. Triggers:
  source_profile, role_arn, mfa_serial, credential_process, AWS_PROFILE, "config
  profile could not be found".
allowed-tools: Bash(agent-aws-config *) Read Grep Glob
---

# Managing AWS profiles with `agent-aws-config`

`agent-aws-config` is a CLI on `$PATH`. Output is one JSON record per line, or
tables and diffs with `--format table` when a person will read it. Errors are one
JSON line on stderr, `{"error", "fixable_by", "hint"}`, with exit code 1.
`fixable_by: agent` means correct your input; `human` means ask the person;
`retry` means run it again.

Use it instead of reading the files yourself: `~/.aws/credentials` holds live
secrets, and this tool always redacts them.

## Rules

1. **Preview, show, then apply.** Every changing command previews and writes
   nothing until you add `--apply`. Previews are safe to run freely. Show the
   person the preview and get their agreement before using `--apply`.
2. **Never use `--cascade`, `--replace` or `keys import --apply` on your own
   initiative.** The first removes several profiles. The others decide which keys
   survive.
3. **Don't work around a refusal by editing the files by hand.** The error says
   what is ambiguous. Pass that on.
4. **A profile existing doesn't prove access.** Nothing here contacts AWS. To test
   a profile, the person can run `aws sts get-caller-identity --profile <name>`,
   which may ask for an MFA code.

## Start here

```bash
agent-aws-config grid       # every login, role and account combination
agent-aws-config doctor     # problems, worst first; exits 1 if any is an ERROR
```

A **login** is a profile that others name as `source_profile`. In `grid`, an empty
`profiles` list means nobody has written that profile, not that AWS would deny it.

`doctor` findings at INFO are notes, not problems. An unused login may be used
directly, and a duplicate may be a name someone relies on, so ask before removing
either.

## Finding and explaining profiles

```bash
agent-aws-config list --account prod,staging --role ReadOnlyRole
agent-aws-config list --credentials static-keys
agent-aws-config show acme-prod
agent-aws-config accounts
```

- `--account` takes names or 12-digit IDs. Names are inferred from profile names.
- `list` filters: `--login`, `--account`, `--role`, `--region`, `--credentials`.
  Commas mean "or", and different flags must all match. `grid` takes the first
  three. A value that no profile has is an error whose `hint` lists the valid ones.
- `show` gives each effective setting and the file it came from. `overrides` is a
  losing value from `config`: when both files set something, `credentials` wins. An
  empty `overrides` means `config` has the setting with no value.
- `chain` reads from the login to the role, for example
  `acme (static keys) → MFA → EngineerRole in prod`.

If a profile "could not be found", run `doctor`. In `config` the header must be
`[profile name]`; in `credentials` it is `[name]`.

## What looks redundant but isn't

- **Repeated `region` and `mfa_serial` lines.** `source_profile` only says whose
  credentials to use. The AWS CLI takes nothing else from it, so shared settings
  can't be moved into a parent profile.
- **A `source_profile` that names its own profile.** `aws-vault` applies `[default]`
  from `config` to every profile, and that line opts out of it. Don't add
  `role_arn` to `[default]` in `config` for the same reason.
- **A profile that only runs `aws configure export-credentials` for another one.** It
  lets tools that can't use an `aws login` session borrow one.

The order of profiles doesn't matter to `aws` or `aws-vault`. A login can come after
the profiles that use it.

`aws login` signs in as `default` unless `--profile` or `AWS_PROFILE` is set, and
then commands that forgot to name a profile start working. Suggest `aws login --profile <login>`.

## Making changes

Each of these previews. Add `--apply` once the person agrees.

```bash
agent-aws-config doctor --fix
agent-aws-config grid add --role ReadOnlyRole --account dev,prod --login acme
agent-aws-config sort
agent-aws-config rename acme-dev-ro acme-dev-readonly
agent-aws-config rm old-login --repoint acme
agent-aws-config login replace acme --mfa-serial arn:aws:iam::999999999999:mfa/new-phone
agent-aws-config keys import acme
```

- `doctor --fix` never changes how a profile behaves.
- `grid add` copies its naming from a similar profile. If it can't, pass
  `--name 'acme-{account}-{role}'`. For an account no profile uses yet, give its
  12-digit ID, or name it first with `accounts name <id> <name>`.
- `sort` changes only the order. Its preview lists the new order, not a diff.
- When suggesting names, go from general to specific, such as
  `acme-<login>-<account>-<role>`, so that sorting groups them. Ask first whether
  runbooks or other people's machines share a name.
- `rm` refuses while other profiles depend on the one being removed, and names them.
- Read `notes` in the result. They cover what the change could not.
- After `--apply`, `backup` is a directory with both files as they were.

Shell aliases, Terraform and other tools' configs may also use a profile's name.
After a rename, offer to search for the old one.

`agent-aws-config usage` lists every command and flag.
