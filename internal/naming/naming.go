// Package naming validates app names and suggests unused ones with a random
// suffix.
package naming

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"k8s.io/apimachinery/pkg/util/rand"
)

// MaxLen is the longest app name: the limit for a label value.
const MaxLen = 63

// SuffixLen is the length of a generated suffix.
const SuffixLen = 6

// Reserved are subcommand names that cannot be app names.
var Reserved = []string{"set", "unset", "list", "import", "convert-to-secret", "run", "help", "completion"}

var namePattern = regexp.MustCompile(`^[a-z]([a-z0-9-]*[a-z0-9])?$`)

// maxTries is how many candidates Suggest tries before giving up.
const maxTries = 10

// Valid reports whether name is a usable app name: matches
// ^[a-z]([a-z0-9-]*[a-z0-9])?$, is at most MaxLen characters, and is not in
// Reserved. The error names the rule broken.
func Valid(name string) error {
	if name == "" {
		return errors.New("app name is empty")
	}
	if len(name) > MaxLen {
		return fmt.Errorf("app name \"%s\" is longer than %d characters", name, MaxLen)
	}
	if !namePattern.MatchString(name) {
		return fmt.Errorf("app name \"%s\" must be lowercase letters, digits and '-', start with a letter and end with a letter or digit", name)
	}
	for _, r := range Reserved {
		if name == r {
			return fmt.Errorf("app name \"%s\" is reserved", name)
		}
	}
	return nil
}

// Suffix returns SuffixLen characters from k8s.io/apimachinery/pkg/util/rand
// String (alphabet bcdfghjklmnpqrstvwxz2456789).
func Suffix() string {
	return rand.String(SuffixLen)
}

// Suggest returns base + "-" + Suffix(), shortening base so the result is at
// most MaxLen and trimming any trailing '-' left by shortening. It calls
// exists for each candidate and returns the first one exists reports false
// for, trying at most 10 candidates before returning an error. An error from
// exists is returned as is. base is assumed to pass Valid.
func Suggest(ctx context.Context, base string, exists func(ctx context.Context, name string) (bool, error)) (string, error) {
	room := MaxLen - 1 - SuffixLen
	for i := 0; i < maxTries; i++ {
		stem := base
		if len(stem) > room {
			stem = strings.TrimRight(stem[:room], "-")
		}
		candidate := stem + "-" + Suffix()
		taken, err := exists(ctx, candidate)
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("no unused name found for \"%s\" after %d tries", base, maxTries)
}
