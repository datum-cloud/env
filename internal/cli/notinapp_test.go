package cli

import (
	"strings"
	"testing"

	"go.datum.net/env/internal/envset"
)

// An object named after the app but not labelled for it is never written to
// or read from: run would ignore it, so keys put there would vanish.
func TestObjectsOutsideAppAreRefused(t *testing.T) {
	const want = "exists but is not part of app web"
	for _, tc := range []struct {
		name  string
		kind  envset.Kind
		stdin string
		args  []string
	}{
		{"set configmap", envset.ConfigMap, "", []string{"set", "--yes", "web", "A=1"}},
		{"set secret", envset.Secret, "s3cr3t-NEW\n", []string{"set", "--secret", "web", "A"}},
		{"unset configmap", envset.ConfigMap, "", []string{"unset", "web", "OLD"}},
		{"unset secret", envset.Secret, "", []string{"unset", "--secret", "web", "OLD"}},
		{"convert configmap", envset.ConfigMap, "", []string{"convert-to-secret", "web", "OLD"}},
		{"convert secret", envset.Secret, "", []string{"convert-to-secret", "web", "OLD"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEnv(t)
			// The app exists through its other object; the one named web of
			// tc.kind is unlabelled.
			other := envset.Secret
			if tc.kind == envset.Secret {
				other = envset.ConfigMap
			}
			e.Fake.Put(other, "web", "web", map[string]string{"OLD": "x", "KEEP": "y"})
			e.Fake.Put(tc.kind, "web", "", map[string]string{"OLD": "s3cr3t-VALUE"})
			e.Stdin = strings.NewReader(tc.stdin)
			err := e.run(tc.args...)
			assertCode(t, err, ExitFailure)
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error = %v, want it to contain %q", err, want)
			}
			e.assertNoValue(err, "s3cr3t-VALUE")
			e.assertNoValue(err, "s3cr3t-NEW")
			if got := e.Fake.Objects[tc.kind]["web"].Data; len(got) != 1 || got["OLD"] != "s3cr3t-VALUE" {
				t.Fatalf("unlabelled object changed: %v", got)
			}
		})
	}
}
