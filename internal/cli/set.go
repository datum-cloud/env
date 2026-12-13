package cli

import (
	"errors"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"go.datum.net/env/internal/envset"
)

// newSetCmd returns `set [--secret] [--yes] [--dry-run] NAME ...`.
func newSetCmd(d *Deps) *cobra.Command {
	var secret, yes, dryRun bool
	cmd := &cobra.Command{
		Use:   "set [--secret] [--yes] [--dry-run] NAME ARG...",
		Short: "Set keys in an app's ConfigMap or Secret",
		Long: `Set keys in app NAME.

Without --secret, each ARG is KEY=VALUE and the keys go into ConfigMap NAME.
With --secret, each ARG is a KEY and the values are read from a no-echo prompt,
or from stdin when there is no terminal (then exactly one KEY). At the prompt,
type or paste the value and press Ctrl-D to end it; Enter adds a newline, so a
value may span lines.`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) < 2 {
				return Usage("set needs NAME and at least one argument; see 'datumctl env set --help'")
			}
			name, argv := args[0], args[1:]
			kind := envset.ConfigMap
			var keys []string
			var values map[string]string
			if secret {
				kind = envset.Secret
				seen := make(map[string]bool)
				for _, arg := range argv {
					if strings.Contains(arg, "=") {
						return Usage("secret values are never taken from the command line; run 'datumctl env set --secret NAME KEY' and enter the value when asked")
					}
					if err := envset.ValidKey(arg); err != nil {
						return Usage("%v", err)
					}
					if seen[arg] {
						return Usage("key \"%s\" given twice", arg)
					}
					seen[arg] = true
					keys = append(keys, arg)
				}
				if !dryRun && !d.Prompt.SecretInput() && len(keys) > 1 {
					return Usage("without a terminal, set --secret reads one value from stdin; give one KEY")
				}
			} else {
				values = make(map[string]string)
				for _, arg := range argv {
					i := strings.IndexByte(arg, '=')
					if i < 0 {
						return Usage("expected KEY=VALUE, got \"%s\"", arg)
					}
					k, v := arg[:i], arg[i+1:]
					if err := envset.ValidKey(k); err != nil {
						return Usage("%v", err)
					}
					if err := envset.ValidValue(v); err != nil {
						return Usage("%s: %v", k, err)
					}
					if _, dup := values[k]; dup {
						return Usage("key \"%s\" given twice", k)
					}
					values[k] = v
					keys = append(keys, k)
				}
			}

			s, err := openStore(cmd, d)
			if err != nil {
				return err
			}
			w := &writeReq{
				d: d, s: s, kind: kind, name: name, keys: keys,
				values: values, yes: yes, dryRun: dryRun,
			}
			if secret {
				w.readValues = func(keys []string) (map[string]string, error) {
					return readSecretValues(d, keys)
				}
			}
			return runWrite(cmd.Context(), w)
		},
	}
	cmd.Flags().BoolVar(&secret, "secret", false, "write to the app's Secret; values are read, never taken from the command line")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "change keys that already have a value without asking")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would change; write nothing")
	return cmd
}

// maxSecretValue caps a value read from stdin at the API's Secret size limit.
const maxSecretValue = 1 << 20

// readSecretValues reads a value for each key: from a no-echo prompt that
// ends at Ctrl-D when stdin is a terminal (even if stderr is redirected),
// otherwise the single key's value from stdin. Either way the value is capped
// at maxSecretValue and has one trailing newline removed. Errors never contain
// a value.
func readSecretValues(d *Deps, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	if d.Prompt.SecretInput() {
		for _, k := range keys {
			v, err := d.Prompt.Secret(k + " (end with Ctrl-D): ")
			if err != nil {
				return nil, Failure("reading %s: %v", k, err)
			}
			v = trimFinalNewline(v)
			if len(v) > maxSecretValue {
				return nil, Failure("%s: value is larger than 1 MiB, the Secret size limit", k)
			}
			if err := validSecretValue(v); err != nil {
				return nil, Failure("%s: %v", k, err)
			}
			out[k] = v
		}
		return out, nil
	}
	if len(keys) != 1 {
		return nil, Usage("without a terminal, set --secret reads one value from stdin; give one KEY")
	}
	// Read past the cap by the longest newline, so a value of exactly the cap
	// plus "\r\n" is accepted and anything longer is not.
	b, err := io.ReadAll(io.LimitReader(d.Stdin, maxSecretValue+3))
	if err != nil {
		return nil, Failure("reading stdin: %v", err)
	}
	v := trimFinalNewline(string(b))
	if len(v) > maxSecretValue {
		return nil, Failure("%s: value is larger than 1 MiB, the Secret size limit", keys[0])
	}
	if err := validSecretValue(v); err != nil {
		return nil, Failure("%s: %v", keys[0], err)
	}
	out[keys[0]] = v
	return out, nil
}

// trimFinalNewline removes one trailing "\r\n" or "\n": the end of the last
// line of a piped file, or the Enter pressed before Ctrl-D at the prompt.
func trimFinalNewline(v string) string {
	switch {
	case strings.HasSuffix(v, "\r\n"):
		return v[:len(v)-2]
	case strings.HasSuffix(v, "\n"):
		return v[:len(v)-1]
	}
	return v
}

// validSecretValue is envset.ValidValue plus a refusal of the empty value: an
// empty Secret almost always means stdin was empty or Enter was pressed by
// mistake, and storing it would silently replace a real value.
func validSecretValue(v string) error {
	if v == "" {
		return errors.New("value is empty")
	}
	return envset.ValidValue(v)
}
