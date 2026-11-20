package cli

import (
	"fmt"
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

A blank value (KEY= with nothing after it, or only '=') is not imported. Every
one is listed after the import, with its line number, so a pasted base64 line
never becomes a key unnoticed. A name that looks like base64 is shortened to
4 characters in that list. Write KEY="" to import a real empty value.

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
			if shell && goos == "windows" {
				return Usage("--shell is not supported on Windows: it reads the environment back over extra file descriptors, which Windows cannot pass to a child process")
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
			// skipped holds the blank values that are not imported. They are
			// reported after the write, or instead of it when nothing is left.
			var skipped []skippedEntry
			if shell {
				src = file
				data, err = d.ShellEnv(cmd.Context(), file)
				if err != nil {
					return Failure("running %s: %v", file, err)
				}
				for k, v := range data {
					if envset.Blank(v) {
						skipped = append(skipped, skippedEntry{Key: k, Value: v})
						delete(data, k)
					}
				}
			} else if hasFile {
				src = file
				r := d.Stdin
				if file == "-" {
					src = "stdin"
				} else {
					f, oerr := os.Open(file)
					if oerr != nil {
						return Failure("reading %s: %v", file, oerr)
					}
					defer func() { _ = f.Close() }()
					r = f
				}
				var entries []dotenv.Entry
				entries, err = dotenv.ParseLines(r)
				if err == nil {
					data = make(map[string]string, len(entries))
					for _, en := range entries {
						// KEY="" is quoted, so it is a deliberate empty value.
						if !en.Quoted && envset.Blank(en.Value) {
							skipped = append(skipped, skippedEntry{Line: en.Line, Key: en.Key, Value: en.Value})
							continue
						}
						data[en.Key] = en.Value
					}
				}
			} else {
				src = envdir
				data, err = dotenv.ReadEnvdir(envdir)
			}
			if err != nil {
				return Failure("reading %s: %v", src, err)
			}
			if len(data) == 0 {
				if len(skipped) > 0 {
					printSkipped(d, skipped)
					return Failure("nothing to import from %s: every value was blank", src)
				}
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
			if err := runWrite(cmd.Context(), &writeReq{
				d: d, s: s, kind: kind, name: name, keys: keys,
				values: data, yes: yes, dryRun: dryRun,
			}); err != nil {
				return err
			}
			if len(skipped) > 0 {
				printSkipped(d, skipped)
			}
			return nil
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

// skippedEntry is a blank value that import did not write. Line is the .env
// line number, or 0 under --shell, which has no lines.
type skippedEntry struct {
	Line  int
	Key   string
	Value string
}

// printSkipped writes the blank-value report to d.Stdout, sorted by line and
// then key. A key is shown only through envset.ReportName.
func printSkipped(d *Deps, skipped []skippedEntry) {
	sort.SliceStable(skipped, func(i, j int) bool {
		if skipped[i].Line != skipped[j].Line {
			return skipped[i].Line < skipped[j].Line
		}
		return skipped[i].Key < skipped[j].Key
	})
	_, _ = fmt.Fprintf(d.Stdout, "Not imported, blank value (%d):\n", len(skipped))
	for _, s := range skipped {
		name := envset.ReportName(s.Key, s.Value)
		if s.Line > 0 {
			_, _ = fmt.Fprintf(d.Stdout, "  line %-4d%s\n", s.Line, name)
		} else {
			_, _ = fmt.Fprintf(d.Stdout, "  %s\n", name)
		}
	}
}
