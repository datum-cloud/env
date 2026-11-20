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
	var secret, yes, dryRun bool
	var file, envdir string
	cmd := &cobra.Command{
		Use:   "import [--secret] [--yes] [--dry-run] NAME (-f FILE | --from-envdir DIR)",
		Short: "Import keys from a .env file or an envdir into an app",
		Long: `Import keys from a .env file (-f, "-" for stdin) or a daemontools envdir
(--from-envdir) into app NAME. The whole file is checked before anything is
written. With --secret the keys go into Secret NAME.`,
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
			name := args[0]
			if err := naming.Valid(name); err != nil {
				return Usage("%v", err)
			}

			var data map[string]string
			var src string
			var err error
			if hasFile {
				src = file
				if file == "-" {
					src = "stdin"
					data, err = dotenv.Parse(d.Stdin)
				} else {
					f, oerr := os.Open(file)
					if oerr != nil {
						return Failure("reading %s: %v", file, oerr)
					}
					defer f.Close()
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
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "change keys that already have a value without asking")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would change; write nothing")
	return cmd
}
