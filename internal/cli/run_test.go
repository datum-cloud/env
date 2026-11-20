package cli

import (
	"reflect"
	"strings"
	"testing"

	"go.datum.net/env/internal/envset"
)

// hasEnv reports whether env contains the exact entry kv.
func hasEnv(env []string, kv string) bool {
	for _, e := range env {
		if e == kv {
			return true
		}
	}
	return false
}

// seedWeb stores a ConfigMap and a Secret for app "web", and sets the
// process environment the child should inherit.
func seedWeb(e *testEnv) {
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1", "B": "2"})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"S": "sec"})
	e.Environ = []string{
		"PATH=/bin",
		"HOME=/home/x",
		"DATUM_TOKEN=tok",
		"DATUM_PROJECT=other",
		"A=from-environ",
		"C=kept",
	}
}

func TestRunBareForm(t *testing.T) {
	e := newTestEnv(t)
	seedWeb(e)

	err := e.run("web", "--", "child", "arg1", "arg2")
	assertCode(t, err, 0)
	if len(e.Execs) != 1 {
		t.Fatalf("Exec calls = %d, want 1", len(e.Execs))
	}
	got := e.Execs[0]
	if got.Path != "/usr/bin/child" {
		t.Errorf("path = %q, want /usr/bin/child", got.Path)
	}
	if want := []string{"child", "arg1", "arg2"}; !reflect.DeepEqual(got.Argv, want) {
		t.Errorf("argv = %q, want %q", got.Argv, want)
	}
	for _, want := range []string{"A=1", "B=2", "S=sec", "PATH=/bin", "HOME=/home/x", "C=kept"} {
		if !hasEnv(got.Env, want) {
			t.Errorf("env missing %q; env = %q", want, got.Env)
		}
	}
	for _, kv := range got.Env {
		if strings.HasPrefix(kv, "DATUM_") {
			t.Errorf("env contains DATUM_ entry %q", kv)
		}
	}
	if hasEnv(got.Env, "A=from-environ") {
		t.Errorf("environ value for A was not overridden by the app")
	}
}

func TestRunRunForm(t *testing.T) {
	e := newTestEnv(t)
	seedWeb(e)

	err := e.run("run", "web", "--", "child", "x")
	assertCode(t, err, 0)
	if len(e.Execs) != 1 {
		t.Fatalf("Exec calls = %d, want 1", len(e.Execs))
	}
	if got := e.Execs[0]; got.Path != "/usr/bin/child" || !reflect.DeepEqual(got.Argv, []string{"child", "x"}) {
		t.Errorf("exec = %q %q, want /usr/bin/child [child x]", got.Path, got.Argv)
	}
	if !hasEnv(e.Execs[0].Env, "S=sec") {
		t.Errorf("env missing S=sec; env = %q", e.Execs[0].Env)
	}
}

func TestRunPassesFlagsAfterDashUntouched(t *testing.T) {
	e := newTestEnv(t)
	seedWeb(e)

	err := e.run("web", "--", "ls", "-la", "--project", "x")
	assertCode(t, err, 0)
	if len(e.Execs) != 1 {
		t.Fatalf("Exec calls = %d, want 1", len(e.Execs))
	}
	if want := []string{"ls", "-la", "--project", "x"}; !reflect.DeepEqual(e.Execs[0].Argv, want) {
		t.Errorf("argv = %q, want %q", e.Execs[0].Argv, want)
	}
}

func TestRunErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		setup    func(e *testEnv)
		wantCode int
		wantMsg  string
	}{
		{
			name:     "missing dash",
			args:     []string{"web", "child"},
			wantCode: 100,
			wantMsg:  "missing '--'",
		},
		{
			name:     "two names before dash",
			args:     []string{"a", "b", "--", "c"},
			wantCode: 100,
			wantMsg:  "expected exactly one app name",
		},
		{
			name:     "nothing after dash",
			args:     []string{"web", "--"},
			wantCode: 100,
			wantMsg:  "no program given after '--'",
		},
		{
			name:     "invalid name",
			args:     []string{"Web", "--", "c"},
			wantCode: 100,
		},
		{
			name:     "unknown app",
			args:     []string{"nope", "--", "c"},
			wantCode: 111,
			wantMsg:  `no app named "nope" in project p`,
		},
		{
			name: "same key with equal values in configmap and secret",
			args: []string{"web", "--", "c"},
			setup: func(e *testEnv) {
				e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"K": "same"})
				e.Fake.Put(envset.Secret, "web", "web", map[string]string{"K": "same"})
			},
			wantCode: 111,
			wantMsg:  "nothing was run",
		},
		{
			name: "colliding secret value never printed",
			args: []string{"web", "--", "c"},
			setup: func(e *testEnv) {
				e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"K": "public"})
				e.Fake.Put(envset.Secret, "web", "web", map[string]string{"K": "s3cr3t-VALUE"})
			},
			wantCode: 111,
			wantMsg:  "nothing was run",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEnv(t)
			if tc.setup != nil {
				tc.setup(e)
			}
			err := e.run(tc.args...)
			assertCode(t, err, tc.wantCode)
			if len(e.Execs) != 0 {
				t.Errorf("Exec was called %d times, want 0", len(e.Execs))
			}
			if tc.wantMsg != "" && (err == nil || !strings.Contains(err.Error(), tc.wantMsg)) {
				t.Errorf("error = %v, want it to contain %q", err, tc.wantMsg)
			}
			e.assertNoValue(err, "s3cr3t-VALUE")
		})
	}
}

func TestEnvWithNoArgsExitsZero(t *testing.T) {
	e := newTestEnv(t)
	err := e.run()
	assertCode(t, err, 0)
	if len(e.Execs) != 0 {
		t.Errorf("Exec was called %d times, want 0", len(e.Execs))
	}
}
