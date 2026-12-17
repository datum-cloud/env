# env

```sh
# env(1) sets FOO for one command
FOO=bar env | grep ^FOO=

# datumctl env sets FOO in app web, then runs env with web's variables
datumctl env set web FOO=bar
datumctl env web -- env | grep ^FOO=
```

[envdir](https://cr.yp.to/daemontools/envdir.html), from daemontools, ran a
program with its environment read from a directory: one file per variable. That
suited software that lived in one place on one machine for years.

[direnv](https://direnv.net) brought the same idea to the shell. It loads a
project's variables when you `cd` into its directory and unloads them when you
leave, so a development environment follows you around the filesystem.

Software is everywhere now. It runs on laptops, in CI, in containers, and in
microVMs that start, do their work and disappear. Their configuration no longer
sits in a directory on the box. It lives in the cloud, and the box is gone before
anyone thinks about it.

`datumctl env` is envdir for that world, and it takes a lesson from direnv.
Where direnv keys variables to a directory, `env` keys them to an app name. The
variables come from a ConfigMap and a Secret in your project, and the program
runs with them and nothing else. Unlike direnv, it doesn't touch your
interactive shell: it runs only the program you name. It uses no daemon, and it
refuses to start on a partial or conflicting configuration. The design is in
[docs/enhancements/env-plugin.md](docs/enhancements/env-plugin.md).

## Install

Install it from the official catalog:

```sh
datumctl plugin install env
```

`datumctl plugin upgrade` updates it to later releases.

To build it from source instead, install the binary and trust it:

```sh
go install ./cmd/datumctl-env      # installs $GOPATH/bin/datumctl-env
datumctl plugin trust env
```

`go install` writes to `$GOBIN` instead when it is set. Either directory must
be on your `PATH` for datumctl to find the plugin.

Trust is pinned to the binary's fingerprint. After every rebuild, run both
commands again.

Confirm it is found:

```sh
datumctl env --help
```

## Prerequisites

- A datumctl session for the project you use. The plugin uses that session's
  credentials; there are no credential files of its own.
- Access to ConfigMaps and Secrets in the project's `default` namespace:
  `get`, `list`, `create` and `patch`.

## Usage

An **app** is every ConfigMap and Secret labelled `env.datum.net/app=NAME`.

```sh
# Run a program with an app's environment
datumctl env web -- ./server --port 8080

# Set config values (ConfigMap `web`)
datumctl env set web PORT=8080 LOG_LEVEL=info

# Set a secret value: prompts without echo, or reads stdin when piped.
# At the prompt, press Ctrl-D to end the value; Enter adds a newline.
datumctl env set --secret web DB_PASSWORD

# See apps, then one app's keys (Secret values show as *****)
datumctl env list
datumctl env list web

# Preview a change without writing
datumctl env set --dry-run web PORT=9090

# Remove keys
datumctl env unset web LOG_LEVEL
datumctl env unset --secret web DB_PASSWORD

# Move a key from the ConfigMap into the Secret, keeping its value
datumctl env convert-to-secret web LOG_LEVEL

# Import a .env file or an envdir
datumctl env import web -f .env
datumctl env import --secret web --from-envdir ./secrets

# Run a file in bash and import what it sets: any shell syntax, multi-line values
datumctl env import --secret --shell web -f app.env

# Store a certificate or key; values may span lines. Pipe the file, or run
# without the redirect, paste at the prompt and press Ctrl-D
datumctl env set --secret web TLS_KEY < key.pem
```

Import skips blank values (`KEY=`, or only `=`) and lists every one it skipped
after the import, so a pasted base64 line never becomes a key unnoticed. Write
`KEY=""` to import a real empty value.

`import --shell` runs the file as code, with your permissions, so use it only
on files you trust. Its output and error text are never shown; a failure names
the line number. It needs bash and is not available on Windows.

When an app name is new, `set` and `import` at a terminal offer a name with a
random suffix, such as `web-x7k2qz`, so two teams don't collide on `web`.
Pressing Enter keeps the name you typed; type `y` to take the suggestion.

`datumctl env run web -- ./server` is the same as the bare form. Use it when an
app name would collide with a subcommand.

Pass `--project` and `--session` as you would for any datumctl command. Without
them the plugin uses the current context.

## Rules that matter

- **Each key lives in one object.** If two objects in an app define the same
  key, `run` refuses, even when the values match. App keys do override the same
  names in your own environment, as with envdir.
- **Secret values never go on the command line.** `set --secret` reads them
  from a prompt or stdin.
- **Changing a key needs confirmation.** At a terminal you are asked. Without
  one, pass `--yes`.
- **Objects that are not labelled for the app are never touched**, even when
  they have the app's name.
- **Failures exit non-zero and write nothing.** Usage errors exit 100, and
  other failures exit 111. `run` execs nothing unless every object is read and
  valid.

## Security note

Masking keeps Secret values out of `list` and other normal output. It is not
access control. Anyone who can run a program with an app's environment can read
its Secret values, for example with `datumctl env web -- printenv DB_PASSWORD`.
Limit access with RBAC on the Secret.

Write access needs the same care as read access. Anyone who can change an app's
ConfigMap or Secret can set variables such as `LD_PRELOAD`, `NODE_OPTIONS` or
`BASH_ENV`, which make the program, or what it starts, load or run their code
wherever the app runs. Grant write access to an app's objects only to people
you would let change the program itself.

## Status

Released. See [Releases](https://github.com/datum-cloud/env/releases) for
versions, and the [design doc](docs/enhancements/env-plugin.md) for what is
built, what is not, and what has been verified.
