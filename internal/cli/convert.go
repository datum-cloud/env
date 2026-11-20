package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"go.datum.net/env/internal/envset"
)

// newConvertCmd returns `convert-to-secret [--dry-run] NAME KEY...`.
func newConvertCmd(d *Deps) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "convert-to-secret [--dry-run] NAME KEY...",
		Short: "Move keys from an app's ConfigMap to its Secret, keeping their values",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConvert(cmd, d, dryRun, args)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would move; write nothing")
	return cmd
}

// convertAction is what convert-to-secret does with one key.
type convertAction int

const (
	// actMove: in the ConfigMap only. Copy to the Secret, then remove.
	actMove convertAction = iota
	// actFinish: in both with equal values. Remove from the ConfigMap only.
	actFinish
	// actDone: in the Secret only. Nothing to do.
	actDone
)

// convertPlan is one key and what to do with it.
type convertPlan struct {
	key string
	act convertAction
}

func runConvert(cmd *cobra.Command, d *Deps, dryRun bool, args []string) error {
	name, keys, err := parseNameKeys("usage: datumctl env convert-to-secret NAME KEY...", args)
	if err != nil {
		return err
	}
	s, err := openStore(cmd, d)
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	cm, err := s.Get(ctx, envset.ConfigMap, name)
	if err != nil {
		return Failure("reading %s %s: %v", envset.ConfigMap, name, err)
	}
	sec, err := s.Get(ctx, envset.Secret, name)
	if err != nil {
		return Failure("reading %s %s: %v", envset.Secret, name, err)
	}
	if cm == nil {
		return Failure("no configmap named %s", name)
	}
	sources, err := s.List(ctx, name)
	if err != nil {
		return Failure("listing app %s: %v", name, err)
	}

	sort.Strings(keys)
	for _, k := range keys {
		for _, src := range envset.Sort(sources) {
			if src.Name == name && (src.Kind == envset.ConfigMap || src.Kind == envset.Secret) {
				continue
			}
			if _, ok := src.Data[k]; ok {
				return Failure("%s is also set in %s; unset it there first", k, src.Label())
			}
		}
	}

	plan := make([]convertPlan, 0, len(keys))
	moveData := map[string]string{}
	var removed []string // move and finish keys, sorted
	for _, k := range keys {
		cmVal, inCM := cm.Data[k]
		var secVal string
		inSec := false
		if sec != nil {
			secVal, inSec = sec.Data[k]
		}
		switch {
		case inCM && !inSec:
			plan = append(plan, convertPlan{k, actMove})
			moveData[k] = cmVal
			removed = append(removed, k)
		case inCM && cmVal == secVal:
			plan = append(plan, convertPlan{k, actFinish})
			removed = append(removed, k)
		case inCM:
			return Failure("%s is set in both configmap %s and secret %s with different values; unset one of them first", k, name, name)
		case inSec:
			plan = append(plan, convertPlan{k, actDone})
		default:
			return Failure("%s is not set in configmap %s", k, name)
		}
	}

	if len(removed) == 0 {
		_, _ = fmt.Fprintf(d.Stdout, "Nothing to convert: %s already in secret %s.\n", strings.Join(keys, ", "), name)
		return nil
	}

	if dryRun {
		_, _ = fmt.Fprintf(d.Stdout, "configmap %s -> secret %s:\n", name, name)
		for _, p := range plan {
			mark := ">"
			if p.act == actDone {
				mark = "="
			}
			_, _ = fmt.Fprintf(d.Stdout, "  %s %s\n", mark, p.key)
		}
		_, _ = fmt.Fprintln(d.Stdout, "(dry run, nothing written)")
		return nil
	}

	if len(moveData) > 0 {
		if _, err := s.SetKeys(ctx, envset.Secret, name, name, moveData); err != nil {
			return Failure("writing secret %s: %v; nothing was removed from configmap %s", name, err, name)
		}
	}
	if err := s.RemoveKeys(ctx, envset.ConfigMap, name, removed); err != nil {
		return Failure("%s written to secret %s but not removed from configmap %s: %v; rerun 'datumctl env convert-to-secret %s %s' to finish",
			strings.Join(removed, ", "), name, name, err, name, strings.Join(removed, " "))
	}

	_, _ = fmt.Fprintf(d.Stdout, "Moved %s from configmap %s to secret %s.\n", strings.Join(removed, ", "), name, name)
	if len(removed) == 1 {
		_, _ = fmt.Fprintln(d.Stderr, "This value was public before; rotate it if it was a real secret.")
	} else {
		_, _ = fmt.Fprintln(d.Stderr, "These values were public before; rotate them if they were real secrets.")
	}
	return nil
}
