package cli

import (
	"strings"
	"testing"

	"go.datum.net/env/internal/envset"
)

func TestListApps(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1", "B": "2"})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"S": "s3cr3t-VALUE"})
	e.Fake.Put(envset.ConfigMap, "api", "api", map[string]string{"X": "y"})

	err := e.run("list")
	assertCode(t, err, 0)
	lines := strings.Split(strings.TrimSpace(e.Stdout.String()), "\n")
	want := [][]string{
		{"APP", "CONFIGMAP", "KEYS", "SECRET", "KEYS"},
		{"api", "1", "0"},
		{"web", "2", "1"},
	}
	if len(lines) != len(want) {
		t.Fatalf("output has %d lines, want %d:\n%s", len(lines), len(want), e.Stdout.String())
	}
	for i, line := range lines {
		if got := strings.Fields(line); strings.Join(got, " ") != strings.Join(want[i], " ") {
			t.Errorf("line %d = %q, want fields %q", i, line, want[i])
		}
	}
	e.assertNoValue(err, "s3cr3t-VALUE")
}

func TestListNoApps(t *testing.T) {
	e := newTestEnv(t)
	err := e.run("list")
	assertCode(t, err, 0)
	if got, want := e.Stdout.String(), "No apps in project p.\n"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

func TestListOneAppShowsConfigMapValuesAndMasksSecrets(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1", "B": "2"})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"S": "s3cr3t-VALUE"})

	err := e.run("list", "web")
	assertCode(t, err, 0)
	want := "configmap web\n  A=1\n  B=2\nsecret web\n  S=*****\n"
	if got := e.Stdout.String(); got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
	e.assertNoValue(err, "s3cr3t-VALUE")
}

func TestListKeysOnly(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1", "B": "2"})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"S": "s3cr3t-VALUE"})

	err := e.run("list", "web", "--keys-only")
	assertCode(t, err, 0)
	want := "configmap web\n  A\n  B\nsecret web\n  S\n"
	if got := e.Stdout.String(); got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
	e.assertNoValue(err, "s3cr3t-VALUE")
}

func TestListUnknownApp(t *testing.T) {
	e := newTestEnv(t)
	err := e.run("list", "nope")
	assertCode(t, err, 111)
}

func TestListUsageErrors(t *testing.T) {
	e := newTestEnv(t)
	assertCode(t, e.run("list", "a", "b"), 100)
	assertCode(t, e.run("list", "Bad"), 100)
}

func TestListQuotesMultilineConfigMapValue(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"CERT": "line1\nline2", "PLAIN": "a b"})
	if err := e.run("list", "web"); err != nil {
		t.Fatalf("list: %v", err)
	}
	want := "configmap web\n  CERT=\"line1\\nline2\"\n  PLAIN=a b\n"
	if got := e.Stdout.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}
