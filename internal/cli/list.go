package cli

import (
	"fmt"
	"sort"
	"strconv"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"go.datum.net/env/internal/envset"
	"go.datum.net/env/internal/naming"
	"go.datum.net/env/internal/store"
)

// maskedValue is how every Secret value is shown. It is always this length.
const maskedValue = "*****"

// newListCmd returns `list [NAME] [--keys-only]`.
func newListCmd(d *Deps) *cobra.Command {
	var keysOnly bool
	cmd := &cobra.Command{
		Use:   "list [NAME] [--keys-only]",
		Short: "List apps, or one app's ConfigMaps and Secrets and their keys",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return Usage("list takes at most one app name")
			}
			s, err := openStore(cmd, d)
			if err != nil {
				return err
			}
			if len(args) == 0 {
				return listApps(cmd, d, s)
			}
			ctx := cmd.Context()
			name := args[0]
			if err := naming.Valid(name); err != nil {
				return Usage("%v", err)
			}
			sources, err := s.List(ctx, name)
			if err != nil {
				return Failure("listing app %s: %v", name, err)
			}
			if len(sources) == 0 {
				return noAppError(cmd, name)
			}
			printSources(d, sources, keysOnly)
			return nil
		},
	}
	cmd.Flags().BoolVar(&keysOnly, "keys-only", false, "show key names without values")
	return cmd
}

// listApps prints one row per app with its ConfigMap and Secret key counts.
func listApps(cmd *cobra.Command, d *Deps, s store.Store) error {
	apps, err := s.Apps(cmd.Context())
	if err != nil {
		return Failure("listing apps: %v", err)
	}
	project, _ := cmd.Root().PersistentFlags().GetString("project")
	if len(apps) == 0 {
		_, _ = fmt.Fprintf(d.Stdout, "No apps in project %s.\n", project)
		return nil
	}
	w := tabwriter.NewWriter(d.Stdout, 0, 8, 3, ' ', 0)
	_, _ = fmt.Fprintln(w, "APP\tCONFIGMAP KEYS\tSECRET KEYS")
	for _, a := range apps {
		_, _ = fmt.Fprintf(w, "%s\t%d\t%d\n", a.Name, a.ConfigMapKeys, a.SecretKeys)
	}
	return w.Flush()
}

// printSources writes each object as a header line followed by its keys in
// sorted order. ConfigMap values are shown; Secret values are masked. With
// keysOnly, no values are shown.
func printSources(d *Deps, sources []envset.Source, keysOnly bool) {
	for _, src := range envset.Sort(sources) {
		_, _ = fmt.Fprintln(d.Stdout, src.Label())
		keys := make([]string, 0, len(src.Data))
		for k := range src.Data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			switch {
			case keysOnly:
				_, _ = fmt.Fprintf(d.Stdout, "  %s\n", k)
			case src.Kind == envset.Secret:
				_, _ = fmt.Fprintf(d.Stdout, "  %s=%s\n", k, maskedValue)
			default:
				_, _ = fmt.Fprintf(d.Stdout, "  %s=%s\n", k, displayValue(src.Data[k]))
			}
		}
	}
}

// displayValue keeps a ConfigMap value on one line: a value holding a newline
// or another control character is printed Go-quoted ("line1\nline2").
func displayValue(v string) string {
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return strconv.Quote(v)
		}
	}
	return v
}
