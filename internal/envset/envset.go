// Package envset holds the pure rules for turning an app's ConfigMaps and
// Secrets into a child process environment. It does no IO. No error from this
// package contains a value; tests assert it.
package envset

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Kind is the type of object a key lives in.
type Kind string

const (
	ConfigMap Kind = "configmap"
	Secret    Kind = "secret"
)

// Source is one object's keys and plaintext values (Secret data already
// base64-decoded).
type Source struct {
	Kind Kind
	Name string
	Data map[string]string
}

// Label returns how messages name the object, e.g. "configmap web".
func (s Source) Label() string { return string(s.Kind) + " " + s.Name }

// CollisionError reports a key held by more than one object. Holders are
// Source.Label() strings in the order Sort puts the sources in.
type CollisionError struct {
	Key     string
	Holders []string
}

func (e *CollisionError) Error() string {
	return fmt.Sprintf("%s is set in more than one object: %s", e.Key, strings.Join(e.Holders, ", "))
}

// ValidKey reports whether k may be an environment variable here: it matches
// ^[A-Za-z_][A-Za-z0-9_]*$ and does not start with "DATUM_". The error names
// the key and the rule it broke.
func ValidKey(k string) error {
	if !validKeyRE.MatchString(k) {
		return fmt.Errorf("invalid key %q: must match [A-Za-z_][A-Za-z0-9_]*", k)
	}
	if strings.HasPrefix(k, "DATUM_") {
		return fmt.Errorf("invalid key %q: DATUM_* keys are reserved", k)
	}
	return nil
}

var validKeyRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ValidValue reports whether v may be a value: it contains no NUL byte, which
// an environment cannot carry. Newlines are allowed, so certificates and keys
// can be values. The error must NOT contain v; it says only which rule was
// broken. Callers prefix the key.
func ValidValue(v string) error {
	if strings.IndexByte(v, 0) >= 0 {
		return fmt.Errorf("value contains a NUL byte")
	}
	return nil
}

// Blank reports whether an imported value carries nothing: it is empty or
// made only of '=' characters. A pasted base64 line ending in "=" or "=="
// parses as a key with exactly such a value.
func Blank(v string) bool {
	return strings.Trim(v, "=") == ""
}

// LooksBase64 reports whether the line name + "=" + value, as it would appear
// in a file, decodes as padded standard or URL-safe base64 (encoding/base64
// StdEncoding or URLEncoding). It is only meaningful when Blank(value). Many
// real names decode by chance ("KEY=" does), so it decides how a name is
// shown, never whether to fail.
func LooksBase64(name, value string) bool {
	if !Blank(value) {
		return false
	}
	token := name + "=" + value
	if _, err := base64.StdEncoding.DecodeString(token); err == nil {
		return true
	}
	_, err := base64.URLEncoding.DecodeString(token)
	return err == nil
}

// ReportName is how a blank variable's name is shown in an import report. A
// name whose line LooksBase64 may be a pasted secret, so only its first 4
// characters (fewer if shorter) and its length are shown:
// "c2Vj… (46 characters, looks like base64)". Any other name is shown in full.
func ReportName(name, value string) string {
	if !LooksBase64(name, value) {
		return name
	}
	runes := []rune(name)
	n := utf8.RuneCountInString(name)
	prefix := name
	if n > 4 {
		prefix = string(runes[:4])
	}
	noun := "characters"
	if n == 1 {
		noun = "character"
	}
	return fmt.Sprintf("%s… (%d %s, looks like base64)", prefix, n, noun)
}

// Sort returns a copy of sources ordered ConfigMaps first, then Secrets, each
// group sorted by Name.
func Sort(sources []Source) []Source {
	out := make([]Source, len(sources))
	copy(out, sources)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ra, rb := kindRank(a.Kind), kindRank(b.Kind); ra != rb {
			return ra < rb
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Name < b.Name
	})
	return out
}

// kindRank orders ConfigMaps before Secrets; unknown kinds come last.
func kindRank(k Kind) int {
	switch k {
	case ConfigMap:
		return 0
	case Secret:
		return 1
	default:
		return 2
	}
}

// Holder returns the Label of the first source in Sort order that holds key,
// excluding the source with kind `skipKind` and name `skipName`, or "" if
// none does.
func Holder(sources []Source, key string, skipKind Kind, skipName string) string {
	for _, s := range Sort(sources) {
		if s.Kind == skipKind && s.Name == skipName {
			continue
		}
		if _, ok := s.Data[key]; ok {
			return s.Label()
		}
	}
	return ""
}

// Assemble validates every key and value of every source and merges them into
// one map. It fails on the first problem, checking sources in Sort order and
// keys in sorted order within each source:
//   - an invalid key: error from ValidKey, prefixed with the source Label
//   - an invalid value: "<KEY> in <label>: " + ValidValue's error
//   - a key held by two or more sources, even with equal values:
//     *CollisionError listing every holder
func Assemble(sources []Source) (map[string]string, error) {
	sorted := Sort(sources)
	out := make(map[string]string)
	for _, s := range sorted {
		label := s.Label()
		for _, k := range sortedKeys(s.Data) {
			if err := ValidKey(k); err != nil {
				return nil, fmt.Errorf("%s: %w", label, err)
			}
			v := s.Data[k]
			if err := ValidValue(v); err != nil {
				return nil, fmt.Errorf("%s in %s: %w", k, label, err)
			}
			if holders := holdersOf(sorted, k); len(holders) > 1 {
				return nil, &CollisionError{Key: k, Holders: holders}
			}
			out[k] = v
		}
	}
	return out, nil
}

// holdersOf returns the Labels of every source holding key, in slice order.
func holdersOf(sorted []Source, key string) []string {
	var holders []string
	for _, s := range sorted {
		if _, ok := s.Data[key]; ok {
			holders = append(holders, s.Label())
		}
	}
	return holders
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Scrub returns environ (KEY=VALUE strings) without any entry whose key
// starts with "DATUM_". Order is preserved.
func Scrub(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, e := range environ {
		if !strings.HasPrefix(envKey(e), "DATUM_") {
			out = append(out, e)
		}
	}
	return out
}

// envKey returns the part of an environ entry before its first '='. An entry
// with no '=' is treated as all key, so it is scrubbed if it looks reserved.
func envKey(e string) string {
	if i := strings.IndexByte(e, '='); i >= 0 {
		return e[:i]
	}
	return e
}

// Merge returns Scrub(environ) with vars overlaid: a key in vars replaces the
// same key in environ. Result is sorted by key, one KEY=VALUE per entry.
func Merge(environ []string, vars map[string]string) []string {
	env := make(map[string]string)
	for _, e := range Scrub(environ) {
		i := strings.IndexByte(e, '=')
		if i < 0 {
			continue
		}
		env[e[:i]] = e[i+1:]
	}
	for k, v := range vars {
		env[k] = v
	}
	out := make([]string, 0, len(env))
	for _, k := range sortedKeys(env) {
		out = append(out, k+"="+env[k])
	}
	return out
}
