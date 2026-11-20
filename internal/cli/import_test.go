package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.datum.net/env/internal/envset"
)

// writeImportFile writes content to a .env file in a fresh temp dir.
func writeImportFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImportDotenvFile(t *testing.T) {
	e := newTestEnv(t)
	path := writeImportFile(t, "# comment\nA=1\nB=\"two words\"\n")

	assertCode(t, e.run("import", "web", "-f", path), 0)

	obj := e.Fake.Objects[envset.ConfigMap]["web"]
	if obj == nil || obj.App != "web" {
		t.Fatalf("configmap web not created with label web: %+v", obj)
	}
	if obj.Data["A"] != "1" || obj.Data["B"] != "two words" {
		t.Errorf("data = %v", obj.Data)
	}
	if !strings.Contains(e.Stdout.String(), "Set 2 keys in configmap web (2 added).") {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
}

func TestImportFromStdin(t *testing.T) {
	e := newTestEnv(t)
	e.Stdin = strings.NewReader("X=1\n")

	assertCode(t, e.run("import", "web", "-f", "-"), 0)
	if writeData(e, envset.ConfigMap, "web")["X"] != "1" {
		t.Errorf("X not imported: %v", writeData(e, envset.ConfigMap, "web"))
	}
}

func TestImportFromEnvdir(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "HOST"), []byte("example.org \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "PORT"), []byte("8080\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	assertCode(t, e.run("import", "web", "--from-envdir", dir), 0)
	d := writeData(e, envset.ConfigMap, "web")
	if d["HOST"] != "example.org" || d["PORT"] != "8080" {
		t.Errorf("data = %v", d)
	}
}

func TestImportSourceFlagsExactlyOne(t *testing.T) {
	e := newTestEnv(t)
	path := writeImportFile(t, "A=1\n")

	assertCode(t, e.run("import", "web", "-f", path, "--from-envdir", t.TempDir()), 100)
	assertCode(t, e.run("import", "web"), 100)
	if n := len(e.Fake.Objects[envset.ConfigMap]); n != 0 {
		t.Errorf("configmaps = %d, want 0", n)
	}
}

func TestImportInvalidKeyWritesNothing(t *testing.T) {
	e := newTestEnv(t)
	path := writeImportFile(t, "GOOD=1\nbad-key=2\n")

	assertCode(t, e.run("import", "web", "-f", path), 111)
	if n := len(e.Fake.Objects[envset.ConfigMap]); n != 0 {
		t.Errorf("configmaps = %d, want 0", n)
	}
}

func TestImportNoKeys(t *testing.T) {
	e := newTestEnv(t)
	path := writeImportFile(t, "# nothing here\n")

	assertCode(t, e.run("import", "web", "-f", path), 111)
	if n := len(e.Fake.Objects[envset.ConfigMap]); n != 0 {
		t.Errorf("configmaps = %d, want 0", n)
	}
}

func TestImportMissingFile(t *testing.T) {
	e := newTestEnv(t)
	assertCode(t, e.run("import", "web", "-f", filepath.Join(t.TempDir(), "nope.env")), 111)
}

func TestImportCollisionWritesNothing(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"A": setTestSecret})
	path := writeImportFile(t, "A=1\nB=2\n")

	err := e.run("import", "web", "-f", path)
	assertCode(t, err, 111)
	if err.Error() != "A is already set in secret web; unset it there first" {
		t.Errorf("error = %q", err)
	}
	if _, ok := e.Fake.Objects[envset.ConfigMap]["web"]; ok {
		t.Error("configmap web written despite collision")
	}
	if _, ok := e.Fake.Objects[envset.Secret]["web"].Data["B"]; ok {
		t.Error("B written despite collision")
	}
	e.assertNoValue(err, setTestSecret)
}

func TestImportExistingKeyNeedsYes(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"A": "1"})
	path := writeImportFile(t, "A=2\n")

	assertCode(t, e.run("import", "web", "-f", path), 100)
	if writeData(e, envset.ConfigMap, "web")["A"] != "1" {
		t.Error("A changed without --yes")
	}

	assertCode(t, e.run("import", "--yes", "web", "-f", path), 0)
	if writeData(e, envset.ConfigMap, "web")["A"] != "2" {
		t.Error("A not changed with --yes")
	}
}

func TestImportSecretNeverPrintsValues(t *testing.T) {
	e := newTestEnv(t)
	path := writeImportFile(t, "DB_PASSWORD="+setTestSecret+"\n")

	err := e.run("import", "--secret", "web", "-f", path)
	assertCode(t, err, 0)
	if got := writeData(e, envset.Secret, "web")["DB_PASSWORD"]; got != setTestSecret {
		t.Errorf("DB_PASSWORD = %q", got)
	}
	if _, ok := e.Fake.Objects[envset.ConfigMap]["web"]; ok {
		t.Error("configmap written by --secret import")
	}
	e.assertNoValue(err, setTestSecret)
}

func TestImportSecretDryRunNoValues(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"DB": setTestSecret})
	path := writeImportFile(t, "DB="+setTestSecret+"\nNEW="+setTestSecret+"\n")

	err := e.run("import", "--dry-run", "--secret", "web", "-f", path)
	assertCode(t, err, 0)
	out := e.Stdout.String()
	if !strings.Contains(out, "  = DB\n") || !strings.Contains(out, "  + NEW\n") {
		t.Errorf("stdout:\n%s", out)
	}
	if _, ok := e.Fake.Objects[envset.Secret]["web"].Data["NEW"]; ok {
		t.Error("dry run wrote NEW")
	}
	e.assertNoValue(err, setTestSecret)
}

// The review's case: a pasted private key line in a .env file must not reach
// stderr. The error names the line number only, and nothing is written.
func TestImportBadLineNeverQuoted(t *testing.T) {
	const keyLine = "MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC+/abc"
	for name, body := range map[string]string{
		"bare key line":     "PORT=1\n" + keyLine + "=\n",
		"multi-line quoted": "PORT=1\nTLS_KEY=\"-----BEGIN PRIVATE KEY-----\n" + keyLine + "=\n-----END PRIVATE KEY-----\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			e := newTestEnv(t)
			e.Stdin = strings.NewReader(body)
			err := e.run("import", "--secret", "web", "-f", "-")
			assertCode(t, err, ExitFailure)
			if !strings.Contains(err.Error(), "line 2:") {
				t.Fatalf("error = %v, want it to name line 2", err)
			}
			e.assertNoValue(err, "MIIEvQIBADANBgkqhkiG9w0B")
			e.assertNoValue(err, "BEGIN PRIVATE KEY")
			if len(e.Fake.Objects[envset.Secret]) != 0 {
				t.Fatal("something was written")
			}
		})
	}
}
