package cli

import (
	"regexp"
	"strings"
	"testing"

	"go.datum.net/env/internal/envset"
)

// setTestSecret is a Secret value that must never appear in output or errors.
const setTestSecret = "s3cr3t-VALUE"

// writeData returns the data of the named object, or nil when it is absent.
func writeData(e *testEnv, kind envset.Kind, name string) map[string]string {
	obj := e.Fake.Objects[kind][name]
	if obj == nil {
		return nil
	}
	return obj.Data
}

func TestSetConfigMapUnseenNonInteractive(t *testing.T) {
	e := newTestEnv(t)
	assertCode(t, e.run("set", "web", "FOO=bar"), 0)

	obj := e.Fake.Objects[envset.ConfigMap]["web"]
	if obj == nil {
		t.Fatal("configmap web not created")
	}
	if obj.App != "web" {
		t.Errorf("label app = %q, want web", obj.App)
	}
	if obj.Data["FOO"] != "bar" {
		t.Errorf("FOO = %q, want bar", obj.Data["FOO"])
	}
	if !strings.Contains(e.Stdout.String(), "Created configmap web.\n") {
		t.Errorf("stdout missing Created line:\n%s", e.Stdout)
	}
	if !strings.Contains(e.Stdout.String(), "Set 1 key in configmap web (1 added).\n") {
		t.Errorf("stdout missing Set line:\n%s", e.Stdout)
	}
	if len(e.Prompt.Asked) != 0 {
		t.Errorf("non-interactive run asked %v", e.Prompt.Asked)
	}
}

// Enter keeps the typed name: a new app is never created under a name the
// person did not type or explicitly accept.
func TestSetUnseenInteractiveDefaultKeepsTypedName(t *testing.T) {
	e := newTestEnv(t)
	e.Prompt.IsInteractive = true
	e.Prompt.Lines = []string{""}
	assertCode(t, e.run("set", "web", "FOO=bar"), 0)
	if writeData(e, envset.ConfigMap, "web")["FOO"] != "bar" {
		t.Fatalf("FOO not written to app web: %v", e.Fake.Objects[envset.ConfigMap])
	}
	if strings.Contains(e.Stderr.String(), "Run it with") {
		t.Errorf("printed a run hint for the typed name:\n%s", e.Stderr)
	}
	if len(e.Prompt.Asked) != 1 || !strings.Contains(e.Prompt.Asked[0], "[N] keep \"web\"") {
		t.Errorf("prompt = %q, want the keep option as the default", e.Prompt.Asked)
	}
}

func TestSetUnseenInteractiveYesUsesSuggestion(t *testing.T) {
	e := newTestEnv(t)
	e.Prompt.IsInteractive = true
	e.Prompt.Lines = []string{"y"}
	assertCode(t, e.run("set", "web", "FOO=bar"), 0)

	re := regexp.MustCompile(`^web-[bcdfghjklmnpqrstvwxz2456789]{6}$`)
	objs := e.Fake.Objects[envset.ConfigMap]
	if len(objs) != 1 {
		t.Fatalf("configmaps = %d, want 1", len(objs))
	}
	for name, obj := range objs {
		if !re.MatchString(name) {
			t.Errorf("name %q does not match suggestion pattern", name)
		}
		if obj.App != name {
			t.Errorf("label app = %q, want %q", obj.App, name)
		}
	}
	if !strings.Contains(e.Stderr.String(), "Run it with") {
		t.Errorf("stderr missing Run it with:\n%s", e.Stderr)
	}
}

func TestSetUnseenInteractiveAnswers(t *testing.T) {
	cases := []struct {
		name     string
		lines    []string
		wantApp  string
		wantCode int
	}{
		{name: "keep typed name", lines: []string{"k"}, wantApp: "web", wantCode: 0},
		{name: "no keeps typed name", lines: []string{"n"}, wantApp: "web", wantCode: 0},
		{name: "other name", lines: []string{"o", "api"}, wantApp: "api", wantCode: 0},
		{name: "unrecognized answer", lines: []string{"zzz"}, wantApp: "", wantCode: 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEnv(t)
			e.Prompt.IsInteractive = true
			e.Prompt.Lines = tc.lines
			assertCode(t, e.run("set", "web", "FOO=bar"), tc.wantCode)
			if tc.wantApp == "" {
				if n := len(e.Fake.Objects[envset.ConfigMap]); n != 0 {
					t.Errorf("configmaps = %d after rejected answer, want 0", n)
				}
				return
			}
			if writeData(e, envset.ConfigMap, tc.wantApp)["FOO"] != "bar" {
				t.Errorf("configmap %s missing FOO=bar", tc.wantApp)
			}
		})
	}
}

func TestSetExistingAppNamesTargetAndAddsWithoutConfirm(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1", "B": "2"})
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"S": setTestSecret})
	e.Prompt.IsInteractive = true

	assertCode(t, e.run("set", "web", "C=3"), 0)

	want := `Writing into app "web" (configmap web, 2 keys; secret web, 1 key).`
	if !strings.Contains(e.Stderr.String(), want) {
		t.Errorf("stderr missing %q:\n%s", want, e.Stderr)
	}
	if len(e.Prompt.Asked) != 0 {
		t.Errorf("adding a new key asked %v", e.Prompt.Asked)
	}
	if writeData(e, envset.ConfigMap, "web")["C"] != "3" {
		t.Errorf("C not added: %v", writeData(e, envset.ConfigMap, "web"))
	}
	e.assertNoValue(nil, setTestSecret)
}

func TestSetChangeInteractiveYes(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1"})
	e.Prompt.IsInteractive = true
	e.Prompt.Confirms = []bool{true}

	assertCode(t, e.run("set", "web", "A=9"), 0)

	if got := writeData(e, envset.ConfigMap, "web")["A"]; got != "9" {
		t.Errorf("A = %q, want 9", got)
	}
	if len(e.Prompt.Asked) != 1 || e.Prompt.Asked[0] != "A already set in configmap web. Change it?" {
		t.Errorf("asked = %v", e.Prompt.Asked)
	}
	if !strings.Contains(e.Stdout.String(), "Set 1 key in configmap web (1 changed).") {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
}

func TestSetChangeInteractiveNo(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1"})
	e.Prompt.IsInteractive = true
	e.Prompt.Confirms = []bool{false}

	assertCode(t, e.run("set", "web", "A=9"), 0)

	if got := writeData(e, envset.ConfigMap, "web")["A"]; got != "1" {
		t.Errorf("A = %q, want 1 (unchanged)", got)
	}
	out := e.Stdout.String()
	if !strings.Contains(out, "Nothing written.") {
		t.Errorf("stdout missing Nothing written:\n%s", out)
	}
	if !regexp.MustCompile(`If you meant a new app, "web-[bcdfghjklmnpqrstvwxz2456789]{6}" is unused\.`).MatchString(out) {
		t.Errorf("stdout missing suggestion:\n%s", out)
	}
}

func TestSetChangeNonInteractiveNeedsYes(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1"})

	assertCode(t, e.run("set", "web", "A=9"), 100)
	if got := writeData(e, envset.ConfigMap, "web")["A"]; got != "1" {
		t.Errorf("A = %q, want 1", got)
	}
}

func TestSetChangeWithYes(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1"})

	assertCode(t, e.run("set", "--yes", "web", "A=9"), 0)
	if got := writeData(e, envset.ConfigMap, "web")["A"]; got != "9" {
		t.Errorf("A = %q, want 9", got)
	}
}

func TestSetSameValueUnchanged(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1"})

	assertCode(t, e.run("set", "web", "A=1"), 0)
	if !strings.Contains(e.Stdout.String(), "Nothing to change in configmap web.") {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
	if strings.Contains(e.Stdout.String(), "Set ") {
		t.Errorf("stdout reports a write:\n%s", e.Stdout)
	}
}

func TestSetMixedUnchangedAndAdded(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1"})

	assertCode(t, e.run("set", "web", "A=1", "N=5"), 0)
	if !strings.Contains(e.Stdout.String(), "Set 1 key in configmap web (1 added, 1 unchanged).") {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
	if writeData(e, envset.ConfigMap, "web")["N"] != "5" {
		t.Errorf("N not written")
	}
}

func TestSetCollisionWithSecret(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"FOO": setTestSecret})

	err := e.run("set", "web", "FOO=bar")
	assertCode(t, err, 111)
	if err.Error() != "FOO is already set in secret web; unset it there first" {
		t.Errorf("error = %q", err)
	}
	e.assertNoValue(err, setTestSecret)
	if _, ok := e.Fake.Objects[envset.ConfigMap]["web"]; ok {
		t.Error("configmap web created despite collision")
	}
}

func TestSetSecretCollisionWithConfigMap(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"FOO": "bar"})
	e.Stdin = strings.NewReader(setTestSecret + "\n")

	err := e.run("set", "--secret", "web", "FOO")
	assertCode(t, err, 111)
	if err.Error() != "FOO is already set in configmap web; unset it there first" {
		t.Errorf("error = %q", err)
	}
	e.assertNoValue(err, setTestSecret)
}

func TestSetCollisionWithOtherLabelledObject(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "extra", "web", map[string]string{"FOO": "bar"})

	err := e.run("set", "web", "FOO=baz")
	assertCode(t, err, 111)
	if err.Error() != "FOO is already set in configmap extra; unset it there first" {
		t.Errorf("error = %q", err)
	}
}

func TestSetSecretInteractive(t *testing.T) {
	e := newTestEnv(t)
	e.Prompt.IsInteractive = true
	e.Prompt.Lines = []string{"k"}
	e.Prompt.Secrets = []string{setTestSecret}

	assertCode(t, e.run("set", "--secret", "web", "DB_PASSWORD"), 0)

	if got := writeData(e, envset.Secret, "web")["DB_PASSWORD"]; got != setTestSecret {
		t.Errorf("DB_PASSWORD = %q", got)
	}
	e.assertNoValue(nil, setTestSecret)
}

func TestSetSecretNonInteractiveStdin(t *testing.T) {
	e := newTestEnv(t)
	e.Stdin = strings.NewReader(setTestSecret + "\n")

	assertCode(t, e.run("set", "--secret", "web", "DB_PASSWORD"), 0)

	if got := writeData(e, envset.Secret, "web")["DB_PASSWORD"]; got != setTestSecret {
		t.Errorf("DB_PASSWORD = %q, want value without newline", got)
	}
	e.assertNoValue(nil, setTestSecret)
}

func TestSetSecretStdinCRLF(t *testing.T) {
	e := newTestEnv(t)
	e.Stdin = strings.NewReader("abc\r\n")

	assertCode(t, e.run("set", "--secret", "web", "K"), 0)
	if got := writeData(e, envset.Secret, "web")["K"]; got != "abc" {
		t.Errorf("K = %q, want abc", got)
	}
}

func TestSetSecretTwoKeysNonInteractive(t *testing.T) {
	e := newTestEnv(t)
	err := e.run("set", "--secret", "web", "A", "B")
	assertCode(t, err, 100)
	if n := len(e.Fake.Objects[envset.Secret]); n != 0 {
		t.Errorf("secrets = %d, want 0", n)
	}
}

func TestSetSecretRejectsKeyValueArg(t *testing.T) {
	e := newTestEnv(t)
	err := e.run("set", "--secret", "web", "DB_PASSWORD="+setTestSecret)
	assertCode(t, err, 100)
	e.assertNoValue(err, setTestSecret)
	if n := len(e.Fake.Objects[envset.Secret]); n != 0 {
		t.Errorf("secrets = %d, want 0", n)
	}
}

func TestSetSecretMultilineValue(t *testing.T) {
	// A PEM file piped in keeps its inner newlines; one trailing newline is
	// dropped, as for any stdin value.
	e := newTestEnv(t)
	pem := "-----BEGIN PRIVATE KEY-----\n" + setTestSecret + "\n-----END PRIVATE KEY-----"
	e.Stdin = strings.NewReader(pem + "\n")
	if err := e.run("set", "--secret", "web", "TLS_KEY"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got := e.Fake.Objects[envset.Secret]["web"].Data["TLS_KEY"]; got != pem {
		t.Fatalf("stored %q, want the PEM block", got)
	}
	e.assertNoValue(nil, setTestSecret)
}

func TestSetNULValueRefused(t *testing.T) {
	e := newTestEnv(t)
	e.Stdin = strings.NewReader(setTestSecret + "\x00x\n")
	err := e.run("set", "--secret", "web", "K")
	assertCode(t, err, ExitFailure)
	e.assertNoValue(err, setTestSecret)
	if n := len(e.Fake.Objects[envset.Secret]); n != 0 {
		t.Errorf("secrets = %d, want 0", n)
	}
}

func TestSetSecretSameValueUnchanged(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"K": setTestSecret})
	e.Stdin = strings.NewReader(setTestSecret + "\n")

	assertCode(t, e.run("set", "--secret", "--yes", "web", "K"), 0)
	if !strings.Contains(e.Stdout.String(), "Nothing to change in secret web.") {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
	e.assertNoValue(nil, setTestSecret)
}

func TestSetDryRunConfigMap(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1", "B": "2"})

	assertCode(t, e.run("set", "--dry-run", "web", "A=1", "B=3", "C=4"), 0)

	out := e.Stdout.String()
	for _, line := range []string{"configmap web:\n", "  = A\n", "  ~ B\n", "  + C\n", "(dry run, nothing written)\n"} {
		if !strings.Contains(out, line) {
			t.Errorf("stdout missing %q:\n%s", line, out)
		}
	}
	d := writeData(e, envset.ConfigMap, "web")
	if _, ok := d["C"]; ok || d["B"] != "2" || len(d) != 2 {
		t.Errorf("dry run wrote: %v", d)
	}
}

func TestSetDryRunSecretReadsNothing(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"S": setTestSecret})

	assertCode(t, e.run("set", "--secret", "--dry-run", "web", "S", "T"), 0)

	out := e.Stdout.String()
	if !strings.Contains(out, "  ~ S\n") || !strings.Contains(out, "  + T\n") {
		t.Errorf("stdout:\n%s", out)
	}
	if _, ok := writeData(e, envset.Secret, "web")["T"]; ok {
		t.Error("dry run wrote T")
	}
	e.assertNoValue(nil, setTestSecret)
}

func TestSetTooFewArgs(t *testing.T) {
	e := newTestEnv(t)
	assertCode(t, e.run("set", "web"), 100)
}

func TestSetBadArgs(t *testing.T) {
	cases := map[string][]string{
		"no equals": {"set", "web", "FOO"},
		"bad key":   {"set", "web", "1FOO=x"},
		"DATUM key": {"set", "web", "DATUM_X=x"},
		"dup key":   {"set", "web", "A=1", "A=2"},
		"bad name":  {"set", "Web", "A=1"},
		"reserved":  {"set", "run", "A=1"},
		"NUL value": {"set", "web", "A=x\x00y"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			e := newTestEnv(t)
			assertCode(t, e.run(args...), 100)
		})
	}
}

func TestSetSecretEmptyValueRefused(t *testing.T) {
	for _, tc := range []struct {
		name        string
		interactive bool
		stdin       string
		secrets     []string
	}{
		{name: "stdin empty", stdin: ""},
		{name: "stdin newline only", stdin: "\n"},
		{name: "prompt empty", interactive: true, secrets: []string{""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEnv(t)
			e.Fake.Put(envset.Secret, "web", "web", map[string]string{"OTHER": "x"})
			e.Prompt.IsInteractive = tc.interactive
			e.Prompt.Secrets = tc.secrets
			e.Stdin = strings.NewReader(tc.stdin)
			err := e.run("set", "--secret", "web", "TOKEN")
			assertCode(t, err, ExitFailure)
			if !strings.Contains(err.Error(), "TOKEN: value is empty") {
				t.Fatalf("error = %v", err)
			}
			if _, ok := e.Fake.Objects[envset.Secret]["web"].Data["TOKEN"]; ok {
				t.Fatal("empty value was written")
			}
		})
	}
}

// At a terminal with stderr redirected, the value must come from the no-echo
// prompt, never from plain stdin, which would echo it as it is typed.
func TestSetSecretStdinTerminalUsesNoEcho(t *testing.T) {
	e := newTestEnv(t)
	e.Prompt.StdinTerminal = true
	e.Prompt.Secrets = []string{"s3cr3t-VALUE", "s3cr3t-OTHER"}
	e.Stdin = strings.NewReader("from-plain-stdin\n")
	if err := e.run("set", "--secret", "web", "A", "B"); err != nil {
		t.Fatalf("set: %v", err)
	}
	got := e.Fake.Objects[envset.Secret]["web"].Data
	if got["A"] != "s3cr3t-VALUE" || got["B"] != "s3cr3t-OTHER" {
		t.Fatalf("values not read through the no-echo prompt: %v", got)
	}
	e.assertNoValue(nil, "s3cr3t-VALUE")
}

func TestSetSecretStdinCapped(t *testing.T) {
	e := newTestEnv(t)
	e.Stdin = strings.NewReader(strings.Repeat("x", maxSecretValue+1))
	err := e.run("set", "--secret", "web", "BIG")
	assertCode(t, err, ExitFailure)
	if !strings.Contains(err.Error(), "BIG: value is larger than 1 MiB") {
		t.Fatalf("error = %v", err)
	}
	if _, ok := e.Fake.Objects[envset.Secret]["web"]; ok {
		t.Fatal("oversized value was written")
	}

	e = newTestEnv(t)
	e.Stdin = strings.NewReader(strings.Repeat("x", maxSecretValue) + "\n")
	if err := e.run("set", "--secret", "web", "MAX"); err != nil {
		t.Fatalf("value at the cap: %v", err)
	}
}
