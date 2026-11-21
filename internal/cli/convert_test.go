package cli

import (
	"errors"
	"strings"
	"testing"

	"go.datum.net/env/internal/envset"
)

func TestConvertMovesOneKeyCreatingSecret(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": secretMarker, "KEEP": "x"})

	err := e.run("convert-to-secret", "web", "FOO")
	assertCode(t, err, 0)
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{"KEEP": "x"})
	sec := e.Fake.Objects[envset.Secret]["web"]
	if sec == nil {
		t.Fatal("secret web was not created")
	}
	if sec.App != "web" {
		t.Errorf("secret label app = %q, want web", sec.App)
	}
	assertData(t, sec.Data, map[string]string{"FOO": secretMarker})
	if !strings.Contains(e.Stdout.String(), "Moved FOO from configmap web to secret web.") {
		t.Errorf("stdout = %q", e.Stdout.String())
	}
	e.assertNoValue(err, secretMarker)
}

func TestConvertMovesSeveralKeys(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": secretMarker, "B": "b", "C": "c"})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"X": "x"})

	err := e.run("convert-to-secret", "web", "B", "A")
	assertCode(t, err, 0)
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{"C": "c"})
	assertData(t, e.Fake.Objects[envset.Secret]["web"].Data, map[string]string{"X": "x", "A": secretMarker, "B": "b"})
	if !strings.Contains(e.Stdout.String(), "Moved A, B from configmap web to secret web.") {
		t.Errorf("stdout = %q", e.Stdout.String())
	}
	e.assertNoValue(err, secretMarker)
}

func TestConvertFinishesInterruptedMove(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": secretMarker})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"FOO": secretMarker})

	err := e.run("convert-to-secret", "web", "FOO")
	assertCode(t, err, 0)
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{})
	assertData(t, e.Fake.Objects[envset.Secret]["web"].Data, map[string]string{"FOO": secretMarker})
	e.assertNoValue(err, secretMarker)
}

func TestConvertConflictingValuesChangesNothing(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": secretMarker, "BAR": "b"})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"FOO": "other"})

	err := e.run("convert-to-secret", "web", "BAR", "FOO")
	assertCode(t, err, 111)
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{"FOO": secretMarker, "BAR": "b"})
	assertData(t, e.Fake.Objects[envset.Secret]["web"].Data, map[string]string{"FOO": "other"})
	e.assertNoValue(err, secretMarker)
}

func TestConvertKeyInNeitherIsFailure(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": secretMarker})

	err := e.run("convert-to-secret", "web", "FOO", "NOPE")
	assertCode(t, err, 111)
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{"FOO": secretMarker})
	if e.Fake.Objects[envset.Secret]["web"] != nil {
		t.Error("secret web was created")
	}
	e.assertNoValue(err, secretMarker)
}

func TestConvertAllDoneIsNoOp(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"OTHER": "o"})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"FOO": secretMarker})

	err := e.run("convert-to-secret", "web", "FOO")
	assertCode(t, err, 0)
	if want := "Nothing to convert: FOO already in secret web."; !strings.Contains(e.Stdout.String(), want) {
		t.Errorf("stdout = %q, want it to contain %q", e.Stdout.String(), want)
	}
	assertData(t, e.Fake.Objects[envset.Secret]["web"].Data, map[string]string{"FOO": secretMarker})
	e.assertNoValue(err, secretMarker)
}

func TestConvertKeyHeldByAnotherObjectIsFailure(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": secretMarker})
	e.Fake.Put(envset.Secret, "extra", "web", map[string]string{"FOO": secretMarker})

	err := e.run("convert-to-secret", "web", "FOO")
	assertCode(t, err, 111)
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{"FOO": secretMarker})
	if e.Fake.Objects[envset.Secret]["web"] != nil {
		t.Error("secret web was created")
	}
	e.assertNoValue(err, secretMarker)
}

func TestConvertMissingConfigMapIsFailure(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"FOO": secretMarker})

	err := e.run("convert-to-secret", "web", "FOO")
	assertCode(t, err, 111)
	e.assertNoValue(err, secretMarker)
}

func TestConvertRemoveFailureSaysHowToFinish(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": secretMarker})
	e.Fake.FailRemove = errors.New("boom")

	err := e.run("convert-to-secret", "web", "FOO")
	assertCode(t, err, 111)
	if err == nil || !strings.Contains(err.Error(), "rerun 'datumctl env convert-to-secret web FOO'") {
		t.Errorf("error = %v, want it to tell the user how to rerun", err)
	}
	assertData(t, e.Fake.Objects[envset.Secret]["web"].Data, map[string]string{"FOO": secretMarker})
	e.assertNoValue(err, secretMarker)
}

func TestConvertDryRunChangesNothing(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": secretMarker})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"DONE": secretMarker})

	err := e.run("convert-to-secret", "--dry-run", "web", "FOO", "DONE")
	assertCode(t, err, 0)
	want := "configmap web -> secret web:\n  = DONE\n  > FOO\n(dry run, nothing written)\n"
	if got := e.Stdout.String(); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	assertData(t, e.Fake.Objects[envset.ConfigMap]["web"].Data, map[string]string{"FOO": secretMarker})
	assertData(t, e.Fake.Objects[envset.Secret]["web"].Data, map[string]string{"DONE": secretMarker})
	e.assertNoValue(err, secretMarker)
}

func TestConvertRotationReminderSingular(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": secretMarker})

	err := e.run("convert-to-secret", "web", "FOO")
	assertCode(t, err, 0)
	want := "This value was public before; rotate it if it was a real secret."
	if !strings.Contains(e.Stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", e.Stderr.String(), want)
	}
	e.assertNoValue(err, secretMarker)
}

func TestConvertRotationReminderPlural(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": secretMarker, "B": "b"})

	err := e.run("convert-to-secret", "web", "A", "B")
	assertCode(t, err, 0)
	want := "These values were public before; rotate them if they were real secrets."
	if !strings.Contains(e.Stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", e.Stderr.String(), want)
	}
	e.assertNoValue(err, secretMarker)
}

func TestConvertBadNameIsUsage(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": secretMarker})

	err := e.run("convert-to-secret", "set", "FOO")
	assertCode(t, err, 100)
	e.assertNoValue(err, secretMarker)
}

func TestConvertDuplicateKeyIsUsage(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": secretMarker})

	err := e.run("convert-to-secret", "web", "FOO", "FOO")
	assertCode(t, err, 100)
	e.assertNoValue(err, secretMarker)
}
