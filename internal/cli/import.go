package cli

import (
	"os"
	"sort"

	"github.com/spf13/cobra"

	"go.datum.net/env/internal/dotenv"
	"go.datum.net/env/internal/envset"
	"go.datum.net/env/internal/naming"
)

// newImportCmd returns `import [--secret] [--yes] [--dry-run] NAME (-f FILE | --from-envdir DIR)`.
func newImportCmd(d *Deps) *cobra.Command {
	var secret, yes, dryRun, shell bool
	var file, envdir string
	cmd := &cobra.Command{
		Use:   "import [--secret] [--yes] [--dry-run] NAME (-f FILE | --from-envdir DIR | --shell -f FILE)",
		Short: "Import keys from a .env file or an envdir into an app",
		Long: `Import keys from a .env file (-f, "-" for stdin) or a daemontools envdir
(--from-envdir) into app NAME. The whole file is checked before anything is
written. With --secret the keys go into Secret NAME.

With --shell, FILE is run in bash and every variable it sets is imported, so
any shell syntax works, including multi-line values. The file is code: it runs
with your permissions, so only use --shell on files you trust. bash starts with
only PATH, HOME, USER, LOGNAME, LANG and TMPDIR, and its output and error text
are never shown; a failure names the line number only.`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return Usage("import needs exactly one NAME; see 'datumctl env import --help'")
			}
			hasFile := cmd.Flags().Changed("file")
			hasDir := cmd.Flags().Changed("from-envdir")
			if hasFile == hasDir {
				return Usage("give exactly one of -f FILE or --from-envdir DIR")
			}
			if shell && (!hasFile || file == "-") {
				return Usage("--shell needs -f FILE, a file on disk; it cannot read stdin or an envdir")
			}
			name := args[0]
			if err := naming.Valid(name); err != nil {
				return Usage("%v", err)
			}

			var data map[string]string
			var src string
			var err error
			if shell {
				src = file
				data, err = d.ShellEnv(cmd.Context(), file)
				if err != nil {
					return Failure("running %s: %v", file, err)
				}
				// A pasted base64 line ending in "=" is an assignment in
				// shell. The variable's name is the secret, so it is never
				// named here.
				for k, v := range data {
					if v == "" && envset.LooksEncoded(k) {
						return Failure("%s sets an empty variable whose name looks like encoded data, usually a pasted line; nothing was imported", file)
					}
				}
			} else if hasFile {
				src = file
				if file == "-" {
					src = "stdin"
					data, err = dotenv.Parse(d.Stdin)
				} else {
					f, oerr := os.Open(file)
					if oerr != nil {
						return Failure("reading %s: %v", file, oerr)
					}
					defer func() { _ = f.Close() }()
					data, err = dotenv.Parse(f)
				}
			} else {
				src = envdir
				data, err = dotenv.ReadEnvdir(envdir)
			}
			if err != nil {
				return Failure("reading %s: %v", src, err)
			}
			if len(data) == 0 {
				return Failure("no keys in %s", src)
			}

			keys := make([]string, 0, len(data))
			for k := range data {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if err := envset.ValidKey(k); err != nil {
					return Failure("%v", err)
				}
				if err := envset.ValidValue(data[k]); err != nil {
					return Failure("%s: %v", k, err)
				}
			}

			kind := envset.ConfigMap
			if secret {
				kind = envset.Secret
			}
			s, err := openStore(cmd, d)
			if err != nil {
				return err
			}
			return runWrite(cmd.Context(), &writeReq{
				d: d, s: s, kind: kind, name: name, keys: keys,
				values: data, yes: yes, dryRun: dryRun,
			})
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", `.env file to import, or "-" for stdin`)
	cmd.Flags().StringVar(&envdir, "from-envdir", "", "daemontools envdir to import")
	cmd.Flags().BoolVar(&secret, "secret", false, "write to the app's Secret")
	cmd.Flags().BoolVar(&shell, "shell", false, "run FILE in bash and import the variables it sets (runs the file as code)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "change keys that already have a value without asking")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would change; write nothing")
	return cmd
}
