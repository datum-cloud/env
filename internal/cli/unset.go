package cli

import (
	"fmt"
	"sort"

	"github.com/spf13/cobra"

	"go.datum.net/env/internal/envset"
	"go.datum.net/env/internal/naming"
)

// newUnsetCmd returns `unset [--secret] [--dry-run] NAME KEY...`.
func newUnsetCmd(d *Deps) *cobra.Command {
	var secret, dryRun bool
	cmd := &cobra.Command{
		Use:   "unset [--secret] [--dry-run] NAME KEY...",
		Short: "Remove keys from an app's ConfigMap, or from its Secret with --secret",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUnset(cmd, d, secret, dryRun, args)
		},
	}
	cmd.Flags().BoolVar(&secret, "secret", false, "remove the keys from the app's Secret instead of its ConfigMap")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show the keys that would be removed; write nothing")
	return cmd
}

func runUnset(cmd *cobra.Command, d *Deps, secret, dryRun bool, args []string) error {
	name, keys, err := parseNameKeys("usage: datumctl env unset [--secret] NAME KEY...", args)
	if err != nil {
		return err
	}
	kind := envset.ConfigMap
	if secret {
		kind = envset.Secret
	}
	s, err := openStore(cmd, d)
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	obj, err := s.Get(ctx, kind, name)
	if err != nil {
		return Failure("reading %s %s: %v", kind, name, err)
	}
	if obj == nil {
		return Failure("no %s named %s", kind, name)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, ok := obj.Data[k]; !ok {
			return Failure("%s is not set in %s %s", k, kind, name)
		}
	}
	if dryRun {
		_, _ = fmt.Fprintf(d.Stdout, "%s %s:\n", kind, name)
		for _, k := range keys {
			_, _ = fmt.Fprintf(d.Stdout, "  - %s\n", k)
		}
		_, _ = fmt.Fprintln(d.Stdout, "(dry run, nothing written)")
		return nil
	}
	if err := s.RemoveKeys(ctx, kind, name, keys); err != nil {
		return Failure("removing keys from %s %s: %v", kind, name, err)
	}
	_, _ = fmt.Fprintf(d.Stdout, "Removed %s from %s %s.\n", keyCount(len(keys)), kind, name)
	return nil
}

// parseNameKeys checks the arguments shared by unset and convert-to-secret:
// at least a NAME and one KEY, a valid NAME, valid keys, and no key given
// twice. usage is the message for too few arguments. It returns a fresh
// slice of keys in the order given.
func parseNameKeys(usage string, args []string) (string, []string, error) {
	if len(args) < 2 {
		return "", nil, Usage("%s", usage)
	}
	name := args[0]
	if err := naming.Valid(name); err != nil {
		return "", nil, Usage("%v", err)
	}
	keys := make([]string, 0, len(args)-1)
	seen := make(map[string]bool, len(args)-1)
	for _, k := range args[1:] {
		if err := envset.ValidKey(k); err != nil {
			return "", nil, Usage("%v", err)
		}
		if seen[k] {
			return "", nil, Usage(`key "%s" given twice`, k)
		}
		seen[k] = true
		keys = append(keys, k)
	}
	return name, keys, nil
}

// keyCount returns "1 key" or "N keys".
func keyCount(n int) string {
	if n == 1 {
		return "1 key"
	}
	return fmt.Sprintf("%d keys", n)
}
