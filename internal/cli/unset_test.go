package cli

import (
	"reflect"
	"strings"
	"testing"

	"go.datum.net/env/internal/envset"
)

// secretMarker is a seeded Secret value. No output or error may contain it.
const secretMarker = "s3cr3t-VALUE"

// assertData fails unless got holds exactly want.
func assertData(t *testing.T, got, want map[string]string) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("data = %v, want %v", got, want)
	}
}

func TestUnsetRemovesOnlyNamedConfigMapKeys(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1", "B": "2", "C": "3", "P": secretMarker})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"S": secretMarker})

	err := e.run("unset", "web", "A", "B")
	assertCode(t, err, 0)
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{"C": "3", "P": secretMarker})
	assertData(t, e.Fake.Objects[envset.Secret]["web"].Data, map[string]string{"S": secretMarker})
	if want := "Removed 2 keys from configmap web."; !strings.Contains(e.Stdout.String(), want) {
		t.Errorf("stdout = %q, want it to contain %q", e.Stdout.String(), want)
	}
	e.assertNoValue(err, secretMarker)
}

func TestUnsetSecretRemovesFromSecretOnly(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1"})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"A": secretMarker, "B": secretMarker})

	err := e.run("unset", "--secret", "web", "A")
	assertCode(t, err, 0)
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{"A": "1"})
	assertData(t, e.Fake.Objects[envset.Secret]["web"].Data, map[string]string{"B": secretMarker})
	if want := "Removed 1 key from secret web."; !strings.Contains(e.Stdout.String(), want) {
		t.Errorf("stdout = %q, want it to contain %q", e.Stdout.String(), want)
	}
	e.assertNoValue(err, secretMarker)
}

func TestUnsetMissingObjectIsFailure(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.Secret, "other", "other", map[string]string{"A": secretMarker})

	err := e.run("unset", "web", "A")
	assertCode(t, err, 111)
	e.assertNoValue(err, secretMarker)
}

func TestUnsetMissingKeyRemovesNothing(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1", "B": secretMarker})

	err := e.run("unset", "web", "A", "NOPE")
	assertCode(t, err, 111)
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{"A": "1", "B": secretMarker})
	e.assertNoValue(err, secretMarker)
}

func TestUnsetDryRunRemovesNothing(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"A": secretMarker, "B": secretMarker})

	err := e.run("unset", "--secret", "--dry-run", "web", "B", "A")
	assertCode(t, err, 0)
	assertData(t, e.Fake.Objects[envset.Secret]["web"].Data, map[string]string{"A": secretMarker, "B": secretMarker})
	want := "secret web:\n  - A\n  - B\n(dry run, nothing written)\n"
	if got := e.Stdout.String(); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	e.assertNoValue(err, secretMarker)
}

func TestUnsetBadNameIsUsage(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "Web", "Web", map[string]string{"A": secretMarker})

	err := e.run("unset", "Web", "A")
	assertCode(t, err, 100)
	e.assertNoValue(err, secretMarker)
}

func TestUnsetDuplicateKeyIsUsage(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": secretMarker})

	err := e.run("unset", "web", "A", "A")
	assertCode(t, err, 100)
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{"A": secretMarker})
	e.assertNoValue(err, secretMarker)
}

func TestUnsetTooFewArgsIsUsage(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": secretMarker})

	err := e.run("unset", "web")
	assertCode(t, err, 100)
	e.assertNoValue(err, secretMarker)
}
