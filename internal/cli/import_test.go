package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.datum.net/env/internal/shellenv"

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

func TestImportShell(t *testing.T) {
	asPlatform(t, "linux")
	const pem = "-----BEGIN PRIVATE KEY-----\ns3cr3t-VALUE\n-----END PRIVATE KEY-----"
	e := newTestEnv(t)
	var ranPath string
	e.ShellEnv = func(_ context.Context, path string) (map[string]string, error) {
		ranPath = path
		return map[string]string{"TLS_KEY": pem, "PORT": "8080"}, nil
	}
	if err := e.run("import", "--secret", "--shell", "web", "-f", "app.env"); err != nil {
		t.Fatalf("import --shell: %v", err)
	}
	if ranPath != "app.env" {
		t.Fatalf("ran %q, want app.env", ranPath)
	}
	got := e.Fake.Objects[envset.Secret]["web"].Data
	if got["TLS_KEY"] != pem || got["PORT"] != "8080" {
		t.Fatalf("stored %q", got)
	}
	e.assertNoValue(nil, "s3cr3t-VALUE")
}

func TestImportShellFailureNamesLineOnly(t *testing.T) {
	asPlatform(t, "linux")
	e := newTestEnv(t)
	e.ShellEnv = func(context.Context, string) (map[string]string, error) {
		return nil, &shellenv.Error{Line: 2, Status: 127}
	}
	err := e.run("import", "--shell", "web", "-f", "app.env")
	assertCode(t, err, ExitFailure)
	want := "running app.env: the file stopped at line 2 (exit status 127)"
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want it to contain %q", err, want)
	}
	if len(e.Fake.Objects[envset.ConfigMap]) != 0 {
		t.Fatal("something was written")
	}
}

func TestImportShellUsage(t *testing.T) {
	asPlatform(t, "linux")
	for name, args := range map[string][]string{
		"stdin":  {"import", "--shell", "web", "-f", "-"},
		"envdir": {"import", "--shell", "web", "--from-envdir", "dir"},
		"no -f":  {"import", "--shell", "web"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newTestEnv(t)
			e.ShellEnv = func(context.Context, string) (map[string]string, error) {
				t.Fatal("the shell ran")
				return nil, nil
			}
			assertCode(t, e.run(args...), ExitUsage)
		})
	}
}

func TestImportShellReservedKeyRefused(t *testing.T) {
	asPlatform(t, "linux")
	e := newTestEnv(t)
	e.ShellEnv = func(context.Context, string) (map[string]string, error) {
		return map[string]string{"DATUM_TOKEN": "x", "A": "1"}, nil
	}
	assertCode(t, e.run("import", "web", "--shell", "-f", "app.env"), ExitFailure)
	if len(e.Fake.Objects[envset.ConfigMap]) != 0 {
		t.Fatal("something was written")
	}
}

func TestImportShellSkipsBlankAndReports(t *testing.T) {
	asPlatform(t, "linux")
	const name = "c2VjcmV0LWJhc2U2NC1ib2R5PT0"
	e := newTestEnv(t)
	e.ShellEnv = func(context.Context, string) (map[string]string, error) {
		return map[string]string{"PORT": "1", "LOG_FILE": "", name: ""}, nil
	}
	err := e.run("import", "--shell", "web", "-f", "app.env")
	assertCode(t, err, 0)
	d := writeData(e, envset.ConfigMap, "web")
	if len(d) != 1 || d["PORT"] != "1" {
		t.Errorf("data = %v, want only PORT", d)
	}
	want := "Not imported, blank value (2):\n  LOG_FILE\n  c2Vj… (27 characters, looks like base64)\n"
	if !strings.HasSuffix(e.Stdout.String(), want) {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
	e.assertNoValue(err, name)
}

func TestImportShellAllBlankFails(t *testing.T) {
	asPlatform(t, "linux")
	e := newTestEnv(t)
	e.ShellEnv = func(context.Context, string) (map[string]string, error) {
		return map[string]string{"A": "", "B": "="}, nil
	}
	err := e.run("import", "--shell", "web", "-f", "app.env")
	assertCode(t, err, ExitFailure)
	if !strings.Contains(err.Error(), "every value was blank") {
		t.Errorf("error = %v", err)
	}
	if !strings.Contains(e.Stdout.String(), "Not imported, blank value (2):\n  A\n  B\n") {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
	if len(e.Fake.Objects[envset.ConfigMap]) != 0 {
		t.Fatal("something was written")
	}
}

func TestImportDotenvSkipsBlankAndKeepsQuotedEmpty(t *testing.T) {
	e := newTestEnv(t)
	e.Stdin = strings.NewReader("PORT=1\nLOG_FILE=\nEMPTY=\"\"\n")

	assertCode(t, e.run("import", "web", "-f", "-"), 0)
	d := writeData(e, envset.ConfigMap, "web")
	if d["PORT"] != "1" {
		t.Errorf("PORT = %q", d["PORT"])
	}
	if v, ok := d["EMPTY"]; !ok || v != "" {
		t.Errorf("EMPTY = %q, present %v", v, ok)
	}
	if _, ok := d["LOG_FILE"]; ok {
		t.Error("LOG_FILE imported despite blank value")
	}
	if !strings.HasSuffix(e.Stdout.String(), "Not imported, blank value (1):\n  line 2   LOG_FILE\n") {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
}

func TestImportDotenvPastedBase64LineNotImported(t *testing.T) {
	const name = "c2VjcmV0LWJhc2U2NC1ib2R5PT0"
	e := newTestEnv(t)
	e.Stdin = strings.NewReader("PORT=1\n" + name + "=\n")

	err := e.run("import", "web", "-f", "-")
	assertCode(t, err, 0)
	d := writeData(e, envset.ConfigMap, "web")
	if d["PORT"] != "1" {
		t.Errorf("PORT = %q", d["PORT"])
	}
	if _, ok := d[name]; ok {
		t.Error("base64 key imported")
	}
	if !strings.Contains(e.Stdout.String(), "  line 2   c2Vj… (27 characters, looks like base64)") {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
	e.assertNoValue(err, "cmV0LWJhc2U2NC1ib2R5PT0")
}

func TestImportDotenvDoublePaddedLineNotImported(t *testing.T) {
	e := newTestEnv(t)
	e.Stdin = strings.NewReader("PORT=1\nabcd==\n")

	assertCode(t, e.run("import", "web", "-f", "-"), 0)
	d := writeData(e, envset.ConfigMap, "web")
	if _, ok := d["abcd"]; ok {
		t.Error("abcd imported despite value \"=\"")
	}
	if d["PORT"] != "1" {
		t.Errorf("PORT = %q", d["PORT"])
	}
}

func TestImportDotenvAllBlankFails(t *testing.T) {
	e := newTestEnv(t)
	path := writeImportFile(t, "A=\nB=\n")

	err := e.run("import", "web", "-f", path)
	assertCode(t, err, ExitFailure)
	if !strings.Contains(err.Error(), "every value was blank") {
		t.Errorf("error = %v", err)
	}
	if !strings.Contains(e.Stdout.String(), "Not imported, blank value (2):\n  line 1   A\n  line 2   B\n") {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
	if len(e.Fake.Objects[envset.ConfigMap]) != 0 {
		t.Fatal("something was written")
	}
}

func TestImportDotenvDryRunPrintsReport(t *testing.T) {
	e := newTestEnv(t)
	path := writeImportFile(t, "A=1\nB=\n")

	assertCode(t, e.run("import", "--dry-run", "web", "-f", path), 0)
	if !strings.Contains(e.Stdout.String(), "Not imported, blank value (1):\n  line 2   B\n") {
		t.Errorf("stdout:\n%s", e.Stdout)
	}
	if len(e.Fake.Objects[envset.ConfigMap]) != 0 {
		t.Fatal("dry run wrote something")
	}
}

func TestImportCollisionPrintsNoReport(t *testing.T) {
	e := newTestEnv(t)
	e.Fake.Put(envset.Secret, "web", "web", map[string]string{"PORT": "x"})
	path := writeImportFile(t, "PORT=1\nB=\n")

	assertCode(t, e.run("import", "web", "-f", path), 111)
	if strings.Contains(e.Stdout.String(), "Not imported") {
		t.Errorf("report printed after a failed write:\n%s", e.Stdout)
	}
}

func TestImportShellRefusedOnWindows(t *testing.T) {
	asPlatform(t, "windows")
	e := newTestEnv(t)
	e.ShellEnv = func(context.Context, string) (map[string]string, error) {
		t.Fatal("the shell ran")
		return nil, nil
	}
	err := e.run("import", "--shell", "web", "-f", "app.env")
	assertCode(t, err, ExitUsage)
	if !strings.Contains(err.Error(), "not supported on Windows") {
		t.Fatalf("error = %v", err)
	}
}
