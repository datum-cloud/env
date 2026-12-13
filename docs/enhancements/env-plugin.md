# `datumctl env` plugin

| | |
|---|---|
| **Status** | Implemented; not released |
| **Author** | Engineering |
| **Created** | 2026-11-19 |

> [!NOTE]
> Sections describe what the plugin does. Anything marked **not built** is planned
> but absent. See [Open questions](#open-questions) for what is undecided.

## Summary

`datumctl env` runs a program with environment variables taken from Datum Cloud
ConfigMaps and Secrets, and manages those objects. It is `envdir` for the cloud:
one command, no shell, no daemon. Written in Go.

## Structure

Matches the other datumctl plugins (`dns`, `compute`):

- Binary `datumctl-env`, source in `cmd/datumctl-env/`.
- Built on `go.datum.net/datumctl/plugin`: `ServeManifest`, `NewRootCmd`,
  `Context()` for org, project, API host and session, `Token()` for credentials.
  No credential files of its own; the session must match the project.
- Release with `.goreleaser-plugin.yaml` and the Release Plugin workflow:
  publishing a GitHub release builds five flat archives
  (`datumctl-env_{Linux,Darwin}_{x86_64,arm64}.tar.gz` and
  `datumctl-env_Windows_x86_64.zip`, each with the binary, `LICENSE` and
  `README.md`) plus `checksums.txt`, and attaches them to the release. There
  is no windows/arm64 archive because datumctl publishes no asset name for it.
  Licensed Apache-2.0.
- Catalog entry `plugins/env.yaml` in `datum-cloud/datumctl-plugins`. The
  workflow's `update-plugin-index` step keeps it current, but it can only
  update an existing entry, so the first release needs a hand-written catalog
  PR; until the entry exists the step skips with a notice. **Entry not added
  yet.**
- CI on every push and pull request, matching `dns`: vet, tests on Linux and
  Windows, golangci-lint with the same `.golangci.yml`, and a build of all six
  release targets. The tests include `test/plugin`, which runs the built
  binary against a real API server; see Verification.
- `run` replaces the plugin process with the child (`syscall.Exec`), so the
  child gets the PID, signals and exit status directly. Windows cannot replace
  a process, so there `run` starts the child as a subprocess attached to the
  same stdin, stdout and stderr, ignores Ctrl-C itself so the child handles
  it, and exits with the child's status. Variable names are case-insensitive
  on Windows, so there an app key replaces an inherited variable that differs
  only in case: the app's `PATH` replaces the inherited `Path`.

## Interface

```
datumctl env NAME -- CHILD [ARG...]
```

`NAME` is an app name. It selects every ConfigMap and every Secret in the
project's `default` namespace labelled `env.datum.net/app=NAME`, and their keys
become the child's environment. Selection is exact and done by the server. An
object made outside the plugin joins an app by carrying the label.
`datumctl env run NAME -- CHILD` is the same command; use it when `NAME` would
collide with a subcommand. There is no namespace option: datumctl supports only
`default`.

Each key belongs to exactly one object in the app. If two objects define the
same key, nothing runs, even when the values match. See Collisions. An app's
keys override the same names in the caller's environment, as with envdir;
that is not a collision.

Managing an app:

```
datumctl env set    NAME KEY=VALUE...             # ConfigMap NAME
datumctl env set    --secret NAME KEY...          # Secret NAME; values from no-echo prompt, or one KEY from stdin
datumctl env convert-to-secret NAME KEY...       # move KEYs from ConfigMap NAME to Secret NAME
datumctl env unset  [--secret] NAME KEY...
datumctl env list   [NAME] [--keys-only]          # apps, or one app's objects and keys
datumctl env import [--secret] NAME (-f FILE | --from-envdir DIR)
datumctl env import [--secret] --shell NAME -f FILE   # run FILE in bash, import what it sets
```

An app exists once it has a labelled object. There is no separate create
step: the first `set` of a ConfigMap key creates ConfigMap `NAME`, and the
first `set --secret` creates Secret `NAME`, each labelled
`env.datum.net/app=NAME`. The two share the app's name with no suffix; they are
different kinds, so the names don't clash. Nothing is created empty. `set`, `unset`, `list`, `import`, `convert-to-secret`
and `run` are reserved and cannot be app names.

## Naming

Two teams can both reach for `web`, so names should carry some entropy. `set`
(and `import`) help when the name is unseen or taken:

- **Unseen `NAME`.** It offers `NAME-` plus a six-character suffix
  (`web-x7k2qz`) and asks whether to use it, keep `NAME` as typed, or enter
  another, then writes. **Enter keeps the name as typed**, so a new app is
  never created under a name the person did not type or explicitly accept
  with `y`. A chosen suggestion is printed so the user can reuse it.
- **`NAME` exists.** It writes without a naming prompt, but says which app it
  is writing into (object names and key counts, never values) and asks before
  changing a key that already has a value. Declining a change to an existing
  key also offers an unused `NAME-xxxxxx`, for the case where the user meant
  a new app.

The suffix comes from `k8s.io/apimachinery/pkg/util/rand.String(6)`, the
generator Kubernetes itself uses. Its alphabet is `bcdfghjklmnpqrstvwxz2456789`:
no vowels, so it can't spell words, and no `0`, `1` or `3`, which are easy to
misread. That gives 27^6 (about 387 million) suffixes, and the plugin checks
the one it offers is unused.

With no TTY (CI, scripts) nothing prompts. An unseen `NAME` is used as typed.
Changing an existing key needs `--yes`; without it the command exits 100.

Names are `[a-z0-9-]`, start with a letter, end with a letter or digit, and
are at most 63 characters, so each is valid as an object name and as a label
value.

## Collisions

A key lives in one place: the ConfigMap or the Secret, never both, and never
in two labelled objects.

- **`set` and `import` refuse a key that another object in the app already
  holds.** `set web FOO=bar` fails when Secret `web` has `FOO`, and
  `set --secret web FOO` fails when ConfigMap `web` has it. The check covers
  every object labelled for the app, not just the two the plugin creates.
  Exit 111; the message names the key and the object that holds it, never a
  value:

  ```
  error: FOO is already set in secret web; unset it there first
  ```

- **`convert-to-secret` takes a key from the ConfigMap into the Secret,
  keeping its value.** `convert-to-secret web FOO` reads `FOO` from ConfigMap
  `web`, writes it to Secret `web`, then removes it from the ConfigMap. No
  value is prompted for or printed. Several keys can move at once.
  - It writes the Secret first, then removes the key from the ConfigMap. If the
    second step fails, the key is in both, `run` refuses, and the error tells
    the user to rerun `convert-to-secret`, which finishes the removal.
  - The value was public before the conversion, so the command reminds the
    user to rotate it.
  - There is no reverse verb. Secret to ConfigMap would make a secret value
    public, so it stays two explicit steps: `unset --secret`, then `set`.
- **`import` checks the whole file first.** If any key collides, nothing is
  written.
- **`run` is the backstop.** Two `set` commands racing, or an object labelled
  by another tool, can still produce a duplicate. `run` lists the key and the
  objects that hold it and execs nothing, even when the values match.

## Import format

A `.env` file is read line by line, and the whole file is checked before
anything is written:

- Blank lines and lines starting with `#` are skipped; a leading `export ` is
  dropped.
- `KEY=VALUE` splits on the first `=`. The key must be a valid variable name.
- A value that opens a quote must close it on the same line, so a pasted PEM
  block fails on its first line instead of its body lines being read as keys.
  Only a `#` comment may follow the closing quote. There is no escape
  processing. For multi-line values, use `--shell`.
- An unquoted value ends at a `#` that follows a space or tab:
  `A=x # note` is `x`, and `A=x#y` is `x#y`.
- **Errors name a line number and never the line's text.** A malformed line is
  often a pasted secret, and errors go to stderr, which is often a CI log.

- **Blank values are not imported, and every one is reported.** An unquoted
  value that is empty or made only of `=` is skipped: `KEY=`, and also the
  lines a pasted base64 block produces, since one ending in `=` or `==`
  parses as a key whose value is `""` or `=`. Write `KEY=""` or `KEY="="` for
  a real empty or `=` value. After the import, a report lists each skipped
  line:

  ```
  Not imported, blank value (2):
    line 4   LOG_FILE
    line 9   c2Vj… (46 characters, looks like base64)
  ```

  A name is shown in full unless its line (`name=` or `name==`) decodes as
  standard or URL-safe base64. Then it may be a pasted secret, so only its
  first 4 characters and its length are shown. Many real names decode by
  chance (`KEY=` does), so decoding only decides how a name is shown, never
  whether the import fails. A line with `=` in the middle, such as a pasted
  URL, splits into an invalid key and fails with its line number. A line with
  no `=` at all fails the same way.

### `--shell`

`import --shell -f FILE` runs FILE in bash and imports every variable it sets,
so any shell syntax works: quoting, escapes, `$VAR` expansion, `$(...)`, and
multi-line values such as `TLS_KEY="$(cat key.pem)"`. It reads the result the
way direnv reads an `.envrc`:

1. bash starts with `--noprofile --norc` and only `PATH`, `HOME`, `USER`,
   `LOGNAME`, `LANG` and `TMPDIR`, so the result does not depend on anyone's
   shell setup.
2. The plugin binary dumps the environment over a private pipe, bash sources
   the file with `set -ae`, and the binary dumps it again over a second pipe.
   Both pipes are closed while the file runs, so the file cannot write into
   either dump.
3. A variable whose value differs between the two dumps is imported. Variables
   bash manages (`PWD`, `OLDPWD`, `SHLVL`, `_`) are left out. A variable the
   file unsets, or sets to the value it already had, is not imported.
4. A variable whose value is empty or made only of `=` is not imported and is
   listed in the same blank-value report, without line numbers. In bash
   `KEY=` and `KEY=""` are the same, so under `--shell` every empty value is
   reported, not imported.

The file's output is discarded, and bash's error text is never shown, because
bash quotes the offending line. `set -e` stops at the first failing command,
and the error names the line number and exit status only. The run times out
after a minute.

**The file is code.** It runs with the caller's permissions, so `--shell` is
opt-in and meant for files the caller trusts. It needs bash, and it is
refused on Windows, which cannot pass the extra file descriptors the dumps
use to a child process. It reads a file on disk, not stdin or an envdir.


## Rules

- **Fail closed.** `datumctl env NAME` execs nothing until every selected
  object is fetched and the whole environment is validated. Exit 111 on
  failure, 100 on usage. A name that selects no objects is an error. There is
  no partial mode: an app is read with one labelled listing per kind, so there
  is no single object to skip.
- **Objects outside the app are never touched.** An object named after the app
  but not labelled `env.datum.net/app=NAME` would be invisible to run, so keys
  written there would vanish. `set`, `import`, `unset` and `convert-to-secret`
  refuse it, and nothing is written.
- **Secret values cannot be empty.** An empty value usually means stdin was
  empty or Enter was pressed by mistake.
- **Never print a Secret value, token or credential.** Messages name keys,
  origins and HTTP statuses. Error text never contains a value of either kind,
  and tests assert it. ConfigMap values are public and `list` shows them.
- **Secret values never go on the command line.** `KEY=VALUE` is accepted for
  ConfigMaps only. Secrets read the value from a no-echo prompt whenever stdin
  is a terminal, even with stderr redirected, so a typed value is never
  echoed. The prompt reads until Ctrl-D, and Enter adds a newline, so a
  pasted key or certificate keeps its lines. Otherwise one value is read from
  stdin. Either way the value is up to 1 MiB, the Secret size limit, and one
  trailing newline is dropped.
- **`set` merges.** It patches keys and creates the object if missing.
  Replacing the whole object needs `--replace`. **Not built.**
- **Same validation on write as on run.** Valid variable names, no NUL bytes
  in values, `DATUM_*` keys refused. Values may span lines, so certificates
  and keys can be stored; `list` prints a multi-line ConfigMap value quoted,
  as `"line1\nline2"`.
- **Credentials do not reach the child.** `DATUM_*` variables are scrubbed,
  in any case, and `DATUM_*` keys are refused in any case, since `datum_x`
  and `DATUM_X` are the same variable on Windows.
- **`--dry-run`** shows a key-level diff; values are never shown.
- **Secret values are masked.** Wherever a Secret key is shown, its value is
  printed as `*****`, always five characters whatever the real length, so the
  output shows the key exists without hinting at its length:
  `DB_PASSWORD=*****`.

## Verification

25 projects reachable from four sessions (production and staging), each run
with the session that owns it:

- `datumctl get configmap` and `get secret` list in all 25.
- `datumctl apply -f ... --dry-run=server` accepts a ConfigMap and a Secret
  (`stringData`) in all 25, and nothing is persisted.
- A session that does not own the project gets Forbidden; that is the only
  failure seen.
- Label selectors are accepted on ConfigMaps and Secrets. One project held
  1674 ConfigMaps, so server-side selection matters.

The built plugin, against a staging project (test apps deleted
afterwards): create by `set` with labels, Secret from stdin, `list` with
masking, run with the Secret reaching the child and no `DATUM_*` variable
leaking, change refused without `--yes`, unchanged detection, collision
refusal, Secret on argv refused, dry-run, `convert-to-secret`, `unset`, the
apps table, and the interactive name suggestion through a pseudo-terminal.

Through `datumctl` itself (installed with `go install`, then
`datumctl plugin trust env`): `--session` and `--project` work before or after
the subcommand, plugin exit codes 100 and 111 reach the shell, and the child's
own exit status does too.

**The harness in `test/plugin`**, modeled on the `dns` plugin's, runs on Linux
and Windows in CI on every push, with no Datum account and no secrets. It runs
the built `datumctl-env` as a subprocess against a real Kubernetes API server
(envtest). A TLS proxy gives that server the production project control-plane
URL and accepts the bearer token, and a stub program stands in for
`datumctl auth get-token`. It covers what the unit tests cannot reach:

- label selectors, paging past 500 objects, merge-patch and base64 handling by
  the real server, and the labels and Secret type that were stored;
- the request URL (the project, and `--project` changing it), the bearer token,
  and the user agent;
- exit codes 100 and 111, and the environment a real child receives: the app's
  values arrive, no `DATUM_*` variable does in any case, and the child's exit
  status comes back;
- `import` with the blank-value report, a pasted key line failing by line
  number with none of it printed, `import --shell` re-running the binary, and
  on Windows its refusal;
- collisions, `convert-to-secret`, and the refusal to touch an unlabelled
  object.

Breaking the user agent or the `DATUM_*` scrub makes it fail. It needs the
envtest binaries (`KUBEBUILDER_ASSETS`): CI installs them, and a local run
without them skips with instructions, so `go test ./...` still works.

An earlier version of CI instead logged in to staging as a service account and
ran `datumctl env` through `datumctl` on Windows. It passed on 2026-11-20 under
PowerShell 7 and Windows PowerShell 5.1, and was replaced because it needed a
credential with the `editor` role on a staging project stored as a repository
secret. In PowerShell, `--` reaches `datumctl` when it is called directly; a
PowerShell function drops `--` as its own end-of-parameters marker.

The interactive paths are driven the same way a person at a keyboard drives
them. Console tests start the built plugin on a pseudo-terminal, a pty on Unix
and a ConPTY pseudo-console on Windows, type into it, and read the screen.
They check that Enter at the name prompt keeps the typed name and `y` takes
the suggestion, that a secret typed at the prompt is stored and never drawn on
the screen, that answering no to a change writes nothing, and that Ctrl-C
while a child runs reaches the child and its exit status comes back. They pass
on Linux and on the Windows CI runner, and fail when Enter takes the
suggestion or the secret prompt echoes.

Not covered on Windows: the live Datum API through `datumctl`, which is no
longer run in CI.

## Open questions

- **Protecting a new app name.** `set` on an existing app writes into it. A
  `--new` flag could refuse when the app exists. Not built.
- **Reading one ConfigMap value.** A `get NAME KEY` command would help scripts.
  It would refuse Secret keys. Not built.
- **Secret masking is not access control.** `datumctl env NAME -- printenv KEY`
  and `datumctl get secret -o yaml` both reveal Secret values to anyone with
  access. Masking only keeps values out of normal output. Real protection
  comes from RBAC.
