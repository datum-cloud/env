package cli

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"go.datum.net/env/internal/envset"
	"go.datum.net/env/internal/naming"
	"go.datum.net/env/internal/store"
)

// writeReq is one set or import with its arguments already parsed. values
// holds the new value of each key whose value is known; a key without one is
// treated as changed when the app already holds it.
type writeReq struct {
	d      *Deps
	s      store.Store
	kind   envset.Kind
	name   string
	keys   []string
	values map[string]string
	// readValues, when set, returns the values of keys. It runs after the
	// confirmations and before the write, and is skipped in dry-run.
	readValues func(keys []string) (map[string]string, error)
	yes        bool
	dryRun     bool
}

// keyState is how a key compares with what the app already holds.
type keyState int

const (
	keyAdded keyState = iota
	keyChanged
	keyUnchanged
)

// writeMarks are the dry-run prefixes for each keyState.
var writeMarks = map[keyState]string{keyAdded: "+", keyChanged: "~", keyUnchanged: "="}

// runWrite is the pipeline shared by set and import: name check, app choice,
// collision check, confirmation, dry-run, value read, and one write.
func runWrite(ctx context.Context, w *writeReq) error {
	if err := naming.Valid(w.name); err != nil {
		return Usage("%v", err)
	}
	keys := append([]string(nil), w.keys...)
	sort.Strings(keys)

	sources, err := w.s.List(ctx, w.name)
	if err != nil {
		return Failure("listing app %s: %v", w.name, err)
	}
	app := w.name
	if len(sources) == 0 && !w.dryRun && w.d.Prompt.Interactive() {
		if app, sources, err = w.chooseName(ctx); err != nil {
			return err
		}
	}
	renamed := app != w.name

	if len(sources) > 0 {
		_, _ = fmt.Fprintf(w.d.Stderr, "Writing into app \"%s\" (%s).\n", app, writeDescribe(sources))
	}
	for _, k := range keys {
		if h := envset.Holder(sources, k, w.kind, app); h != "" {
			return Failure("%s is already set in %s; unset it there first", k, h)
		}
	}

	states := writeClassify(sources, w.kind, app, keys, w.values)
	if changed := writeKeysIn(keys, states, keyChanged); len(changed) > 0 && !w.yes && !w.dryRun {
		if !w.d.Prompt.Interactive() {
			return Usage("%s already set in %s %s; pass --yes to change it", strings.Join(changed, ", "), w.kind, app)
		}
		for _, k := range changed {
			ok, err := w.d.Prompt.Confirm(fmt.Sprintf("%s already set in %s %s. Change it?", k, w.kind, app))
			if err != nil {
				return Failure("reading answer: %v", err)
			}
			if !ok {
				_, _ = fmt.Fprintln(w.d.Stdout, "Nothing written.")
				sug, err := naming.Suggest(ctx, w.name, w.appExists)
				if err != nil {
					return Failure("suggesting a name: %v", err)
				}
				_, _ = fmt.Fprintf(w.d.Stdout, "If you meant a new app, \"%s\" is unused.\n", sug)
				return nil
			}
		}
	}

	if w.dryRun {
		_, _ = fmt.Fprintf(w.d.Stdout, "%s %s:\n", w.kind, app)
		for _, k := range keys {
			_, _ = fmt.Fprintf(w.d.Stdout, "  %s %s\n", writeMarks[states[k]], k)
		}
		_, _ = fmt.Fprintln(w.d.Stdout, "(dry run, nothing written)")
		return nil
	}

	if w.readValues != nil {
		if w.values, err = w.readValues(keys); err != nil {
			return err
		}
		states = writeClassify(sources, w.kind, app, keys, w.values)
	}

	data := make(map[string]string)
	var added, changed, unchanged int
	for _, k := range keys {
		switch states[k] {
		case keyAdded:
			added++
			data[k] = w.values[k]
		case keyChanged:
			changed++
			data[k] = w.values[k]
		default:
			unchanged++
		}
	}
	if len(data) == 0 {
		_, _ = fmt.Fprintf(w.d.Stdout, "Nothing to change in %s %s.\n", w.kind, app)
		return nil
	}

	created, err := w.s.SetKeys(ctx, w.kind, app, app, data)
	if err != nil {
		return Failure("writing %s %s: %v", w.kind, app, err)
	}
	if created {
		_, _ = fmt.Fprintf(w.d.Stdout, "Created %s %s.\n", w.kind, app)
	}
	_, _ = fmt.Fprintf(w.d.Stdout, "Set %s in %s %s (%s).\n", writeKeyCount(added+changed), w.kind, app, writeTally(added, changed, unchanged))
	if renamed {
		_, _ = fmt.Fprintf(w.d.Stderr, "Run it with: datumctl env %s -- CMD\n", app)
	}
	return nil
}

// chooseName handles an unseen name at a terminal: it offers a suggested
// name, keeps the typed one, or takes another. It returns the chosen app and
// its current sources.
func (w *writeReq) chooseName(ctx context.Context) (string, []envset.Source, error) {
	sug, err := naming.Suggest(ctx, w.name, w.appExists)
	if err != nil {
		return "", nil, Failure("suggesting a name: %v", err)
	}
	_, _ = fmt.Fprintf(w.d.Stderr, "No app named \"%s\". Short names collide easily.\n", w.name)
	// Enter keeps the name as typed: a new app is never created under a name
	// the person did not type or explicitly accept.
	ans, err := w.d.Prompt.Line(fmt.Sprintf("Use \"%s\" instead? [y] use it  [N] keep \"%s\"  [o] other name: ", sug, w.name))
	if err != nil {
		return "", nil, Failure("reading answer: %v", err)
	}
	switch strings.ToLower(strings.TrimSpace(ans)) {
	case "y", "yes":
		return sug, nil, nil
	case "", "n", "no", "k":
		return w.name, nil, nil
	case "o":
		other, err := w.d.Prompt.Line("App name: ")
		if err != nil {
			return "", nil, Failure("reading answer: %v", err)
		}
		other = strings.TrimSpace(other)
		if err := naming.Valid(other); err != nil {
			return "", nil, Usage("%v", err)
		}
		srcs, err := w.s.List(ctx, other)
		if err != nil {
			return "", nil, Failure("listing app %s: %v", other, err)
		}
		return other, srcs, nil
	}
	return "", nil, Usage("unrecognized answer \"%s\"", ans)
}

// appExists reports whether app has any labelled object.
func (w *writeReq) appExists(ctx context.Context, app string) (bool, error) {
	srcs, err := w.s.List(ctx, app)
	return len(srcs) > 0, err
}

// writeClassify compares each key with the target object (kind and app). A
// key the target lacks is added. A key it holds is unchanged only when its
// new value is known and equal; otherwise it is changed.
func writeClassify(sources []envset.Source, kind envset.Kind, app string, keys []string, values map[string]string) map[string]keyState {
	var target map[string]string
	for _, s := range sources {
		if s.Kind == kind && s.Name == app {
			target = s.Data
		}
	}
	out := make(map[string]keyState, len(keys))
	for _, k := range keys {
		old, exists := target[k]
		v, known := values[k]
		switch {
		case !exists:
			out[k] = keyAdded
		case known && v == old:
			out[k] = keyUnchanged
		default:
			out[k] = keyChanged
		}
	}
	return out
}

// writeKeysIn returns the keys (in order) whose state is want.
func writeKeysIn(keys []string, states map[string]keyState, want keyState) []string {
	var out []string
	for _, k := range keys {
		if states[k] == want {
			out = append(out, k)
		}
	}
	return out
}

// writeDescribe names every source with its key count, for the "Writing into"
// notice. It never includes values.
func writeDescribe(sources []envset.Source) string {
	parts := make([]string, 0, len(sources))
	for _, s := range envset.Sort(sources) {
		parts = append(parts, fmt.Sprintf("%s %s, %s", s.Kind, s.Name, writeKeyCount(len(s.Data))))
	}
	return strings.Join(parts, "; ")
}

// writeKeyCount returns "1 key" or "N keys".
func writeKeyCount(n int) string {
	if n == 1 {
		return "1 key"
	}
	return fmt.Sprintf("%d keys", n)
}

// writeTally returns the non-zero parts of "a added, c changed, u unchanged".
func writeTally(added, changed, unchanged int) string {
	var parts []string
	if added > 0 {
		parts = append(parts, fmt.Sprintf("%d added", added))
	}
	if changed > 0 {
		parts = append(parts, fmt.Sprintf("%d changed", changed))
	}
	if unchanged > 0 {
		parts = append(parts, fmt.Sprintf("%d unchanged", unchanged))
	}
	return strings.Join(parts, ", ")
}
