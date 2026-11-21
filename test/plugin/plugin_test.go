package plugin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// appLabel is written out, not imported from the plugin, so a rename there
// fails these tests instead of silently agreeing with itself.
const (
	appLabel  = "env.datum.net/app"
	namespace = "default"
)

var nonName = regexp.MustCompile(`[^a-z0-9]+`)

// newApp returns an app name unique to the test and removes everything
// labelled for it afterwards.
func newApp(t *testing.T) string {
	t.Helper()
	app := "e2e-" + strings.Trim(nonName.ReplaceAllString(strings.ToLower(t.Name()), "-"), "-")
	if len(app) > 60 {
		app = app[:60]
	}
	t.Cleanup(func() {
		ctx := context.Background()
		opts := metav1.ListOptions{LabelSelector: appLabel + "=" + app}
		_ = h.k8s.CoreV1().ConfigMaps(namespace).DeleteCollection(ctx, metav1.DeleteOptions{}, opts)
		_ = h.k8s.CoreV1().Secrets(namespace).DeleteCollection(ctx, metav1.DeleteOptions{}, opts)
	})
	return app
}

func configMap(t *testing.T, name string) *corev1.ConfigMap {
	t.Helper()
	cm, err := h.k8s.CoreV1().ConfigMaps(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("getting configmap %s: %v", name, err)
	}
	return cm
}

func secret(t *testing.T, name string) *corev1.Secret {
	t.Helper()
	s, err := h.k8s.CoreV1().Secrets(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("getting secret %s: %v", name, err)
	}
	return s
}

func mustContain(t *testing.T, what, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%s does not contain %q:\n%s", what, want, got)
		}
	}
}

func mustNotContain(t *testing.T, what, got string, unwanted ...string) {
	t.Helper()
	for _, bad := range unwanted {
		if strings.Contains(got, bad) {
			t.Errorf("%s contains %q:\n%s", what, bad, got)
		}
	}
}

func TestManifest(t *testing.T) {
	r := plugin(t, "", "--plugin-manifest")
	r.wantCode(t, 0)
	var m struct {
		Name       string `json:"name"`
		APIVersion int    `json:"api_version"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &m); err != nil {
		t.Fatalf("manifest is not JSON: %v\n%s", err, r.stdout)
	}
	if m.Name != "env" || m.APIVersion != 1 {
		t.Fatalf("manifest = %+v, want name env and api_version 1", m)
	}
}

// The core journey, end to end: set config and a secret, list them with the
// secret masked, run a child that sees both, and get the child's status back.
func TestRoundTrip(t *testing.T) {
	app := newApp(t)
	const secretValue = "s3cr3t-token-value"

	plugin(t, "", "set", app, "PORT=8080", "LOG_LEVEL=info").wantCode(t, 0)
	plugin(t, secretValue+"\n", "set", "--secret", app, "TOKEN").wantCode(t, 0)

	list := plugin(t, "", "list", app)
	list.wantCode(t, 0)
	mustContain(t, "list", list.stdout, "PORT=8080", "LOG_LEVEL=info", "TOKEN=*****")
	mustNotContain(t, "list", list.stdout+list.stderr, secretValue)

	// The child gets the app's values and none of the DATUM_ variables the
	// harness injected, in either case.
	run := plugin(t, "", app, "--", h.child, "PORT", "LOG_LEVEL", "TOKEN", "MISSING", "exit=7")
	run.wantCode(t, 7)
	mustContain(t, "run output", run.stdout,
		"PORT=8080\n", "LOG_LEVEL=info\n", "TOKEN="+secretValue+"\n", "MISSING=<unset>\n", "DATUM_VARS=\n")

	// The same through the explicit form.
	plugin(t, "", "run", app, "--", h.child, "exit=0").wantCode(t, 0)
}

// What the API server stored is what the plugin meant to send: labels, the
// Secret type, and base64 handled on the wire. A fake clientset cannot show it.
func TestServerStoresWhatWeSend(t *testing.T) {
	app := newApp(t)
	plugin(t, "", "set", app, "A=1").wantCode(t, 0)
	plugin(t, "p@ss w0rd\n", "set", "--secret", app, "PASSWORD").wantCode(t, 0)

	cm := configMap(t, app)
	if cm.Labels[appLabel] != app || cm.Data["A"] != "1" {
		t.Errorf("configmap = labels %v data %v", cm.Labels, cm.Data)
	}
	s := secret(t, app)
	if s.Labels[appLabel] != app || s.Type != corev1.SecretTypeOpaque {
		t.Errorf("secret = labels %v type %q", s.Labels, s.Type)
	}
	if got := string(s.Data["PASSWORD"]); got != "p@ss w0rd" {
		t.Errorf("secret PASSWORD = %q, want the value with one trailing newline removed", got)
	}

	// Changing and removing keys goes through the server's merge patch.
	plugin(t, "", "set", "--yes", app, "A=2", "B=3").wantCode(t, 0)
	plugin(t, "", "unset", app, "B").wantCode(t, 0)
	cm = configMap(t, app)
	if cm.Data["A"] != "2" || len(cm.Data) != 1 {
		t.Errorf("after set and unset, configmap data = %v, want only A=2", cm.Data)
	}
}

// Every request carries the project in its URL, the token from the
// credentials helper, and the plugin's user agent; --project changes the URL.
func TestRequestShape(t *testing.T) {
	app := newApp(t)
	_ = os.Remove(h.helperLog)
	h.proxy.Reset()
	plugin(t, "", "set", app, "A=1").wantCode(t, 0)

	reqs := h.proxy.Requests()
	if len(reqs) == 0 {
		t.Fatal("the plugin made no requests")
	}
	for _, r := range reqs {
		if !r.Matched || r.Project != testProject {
			t.Errorf("request %s %s: matched=%v project=%q, want project %q",
				r.Method, r.Path, r.Matched, r.Project, testProject)
		}
		if r.Token != testToken {
			t.Errorf("request %s %s sent token %q, want the helper's %q", r.Method, r.Path, r.Token, testToken)
		}
		if r.UserAgent != "datumctl-env" {
			t.Errorf("request %s %s user agent = %q, want datumctl-env", r.Method, r.Path, r.UserAgent)
		}
	}
	log, err := os.ReadFile(h.helperLog)
	if err != nil {
		t.Fatalf("the credentials helper was never run: %v", err)
	}
	mustContain(t, "helper log", string(log), "auth get-token")

	// --project changes the project in the URL. The proxy forwards every
	// project to the one API server, so the objects listed do not change; the
	// URL is what is checked.
	h.proxy.Reset()
	plugin(t, "", "--project", "other-project", "list").wantCode(t, 0)
	reqs = h.proxy.Requests()
	if len(reqs) == 0 {
		t.Fatal("list made no requests")
	}
	for _, req := range reqs {
		if req.Project != "other-project" {
			t.Errorf("--project other-project sent a request for project %q", req.Project)
		}
	}
}

func TestImportReportsBlankValues(t *testing.T) {
	app := newApp(t)
	file := filepath.Join(t.TempDir(), "app.env")
	body := "PORT=1\nLOG_FILE=\nEMPTY=\"\"\nc2VjcmV0LWJhc2U2NC1ib2R5PT0=\nREGION=us # comment\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	r := plugin(t, "", "import", app, "-f", file)
	r.wantCode(t, 0)
	mustContain(t, "report", r.stdout,
		"Not imported, blank value (2):",
		"line 2   LOG_FILE",
		"line 4   c2Vj… (27 characters, looks like base64)")
	// Only the first characters of a name that decodes as base64 are shown.
	mustNotContain(t, "output", r.stdout+r.stderr, "c2VjcmV0LWJhc2U2NC1ib2R5")

	data := configMap(t, app).Data
	if data["PORT"] != "1" || data["REGION"] != "us" {
		t.Errorf("data = %v", data)
	}
	if v, ok := data["EMPTY"]; !ok || v != "" {
		t.Errorf("EMPTY=\"\" should import as an empty value, got %q present=%v", v, ok)
	}
	for _, k := range []string{"LOG_FILE", "c2VjcmV0LWJhc2U2NC1ib2R5PT0"} {
		if _, ok := data[k]; ok {
			t.Errorf("blank key %q was imported", k)
		}
	}

	// A pasted private-key line fails by line number and prints none of it.
	bad := filepath.Join(t.TempDir(), "bad.env")
	pasted := "PORT=2\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC+/abc=\n"
	if err := os.WriteFile(bad, []byte(pasted), 0o600); err != nil {
		t.Fatal(err)
	}
	r = plugin(t, "", "import", app, "-f", bad)
	r.wantCode(t, 111)
	mustContain(t, "error", r.stderr, "line 2:")
	mustNotContain(t, "output", r.stdout+r.stderr, "MIIEvQIBADANBgkq")
}

func TestCollisionConvertAndUnset(t *testing.T) {
	app := newApp(t)
	plugin(t, "", "set", app, "FOO=1").wantCode(t, 0)

	// A key lives in one object only.
	r := plugin(t, "1\n", "set", "--secret", app, "FOO")
	r.wantCode(t, 111)
	mustContain(t, "error", r.stderr, "FOO is already set in configmap "+app+"; unset it there first")

	// convert-to-secret moves it, keeping the value.
	plugin(t, "", "convert-to-secret", app, "FOO").wantCode(t, 0)
	if _, ok := configMap(t, app).Data["FOO"]; ok {
		t.Error("FOO is still in the configmap after convert-to-secret")
	}
	if got := string(secret(t, app).Data["FOO"]); got != "1" {
		t.Errorf("secret FOO = %q, want 1", got)
	}
	list := plugin(t, "", "list", app)
	mustContain(t, "list", list.stdout, "FOO=*****")

	plugin(t, "", "unset", "--secret", app, "FOO").wantCode(t, 0)
	if n := len(secret(t, app).Data); n != 0 {
		t.Errorf("secret still holds %d keys after unset", n)
	}
}

// An object named after the app but missing its label would be invisible to
// run, so keys written there would vanish. The plugin refuses to touch it.
func TestUnlabelledObjectIsNeverTouched(t *testing.T) {
	app := newApp(t)
	_, err := h.k8s.CoreV1().ConfigMaps(namespace).Create(context.Background(), &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: app, Namespace: namespace},
		Data:       map[string]string{"KEEP": "me"},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = h.k8s.CoreV1().ConfigMaps(namespace).Delete(context.Background(), app, metav1.DeleteOptions{})
	})

	r := plugin(t, "", "set", "--yes", app, "A=1")
	r.wantCode(t, 111)
	mustContain(t, "error", r.stderr, "exists but is not part of app "+app)
	if data := configMap(t, app).Data; len(data) != 1 || data["KEEP"] != "me" {
		t.Errorf("the unlabelled configmap changed: %v", data)
	}
}

func TestExitCodes(t *testing.T) {
	cases := []struct {
		name string
		args []string
		code int
	}{
		{"too few arguments to set", []string{"set", "web"}, 100},
		{"invalid app name", []string{"set", "Web", "A=1"}, 100},
		{"missing double dash", []string{"someapp", "true"}, 100},
		{"unknown app", []string{"nosuchapp", "--", h.child}, 111},
		{"secret value on the command line", []string{"set", "--secret", "web", "TOKEN=hunter2"}, 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := plugin(t, "", tc.args...)
			r.wantCode(t, tc.code)
			mustNotContain(t, "output", r.stdout+r.stderr, "hunter2")
		})
	}
}

// A value with newlines, such as a PEM block, is stored and read back intact.
func TestMultilineSecret(t *testing.T) {
	app := newApp(t)
	pem := "-----BEGIN PRIVATE KEY-----\nZmFrZS1rZXktZm9yLXRlc3Rpbmc=\n-----END PRIVATE KEY-----"
	plugin(t, pem+"\n", "set", "--secret", app, "TLS_KEY").wantCode(t, 0)
	if got := string(secret(t, app).Data["TLS_KEY"]); got != pem {
		t.Errorf("stored %q, want the PEM block with its inner newlines", got)
	}
	run := plugin(t, "", app, "--", h.child, "TLS_KEY")
	run.wantCode(t, 0)
	mustContain(t, "run output", run.stdout, "TLS_KEY="+pem+"\n")
}

// More objects than one page: the server's paging, which a fake cannot show.
func TestListPagesThroughManyObjects(t *testing.T) {
	app := newApp(t)
	const n = 620 // the plugin lists 500 at a time
	ctx := context.Background()
	for i := 0; i < n; i++ {
		_, err := h.k8s.CoreV1().ConfigMaps(namespace).Create(ctx, &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      fmt.Sprintf("%s-part-%03d", app, i),
				Namespace: namespace,
				Labels:    map[string]string{appLabel: app},
			},
			Data: map[string]string{fmt.Sprintf("K%d", i): "v"},
		}, metav1.CreateOptions{})
		if err != nil {
			t.Fatalf("creating configmap %d: %v", i, err)
		}
	}

	list := plugin(t, "", "list", app, "--keys-only")
	list.wantCode(t, 0)
	if got := strings.Count(list.stdout, "configmap "+app+"-part-"); got != n {
		t.Errorf("list shows %d objects, want %d", got, n)
	}
	run := plugin(t, "", app, "--", h.child, "K0", "K499", "K500", fmt.Sprintf("K%d", n-1))
	run.wantCode(t, 0)
	mustContain(t, "run output", run.stdout, "K0=v\n", "K499=v\n", "K500=v\n", fmt.Sprintf("K%d=v\n", n-1))
}

// import --shell runs the file in bash and re-executes the plugin binary to
// read the environment back, which only the built binary can show. Windows
// cannot pass the extra file descriptors it needs, so it refuses.
func TestImportShell(t *testing.T) {
	app := newApp(t)
	file := filepath.Join(t.TempDir(), "app.env")
	body := "CERT=\"$(printf 'line1\\nline2')\"\nWORKERS=$((2 * 4))\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS == "windows" {
		r := plugin(t, "", "import", "--shell", app, "-f", file)
		r.wantCode(t, 100)
		mustContain(t, "error", r.stderr, "not supported on Windows")
		return
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not on PATH")
	}
	r := plugin(t, "", "import", "--shell", app, "-f", file)
	r.wantCode(t, 0)
	data := configMap(t, app).Data
	if data["CERT"] != "line1\nline2" || data["WORKERS"] != "8" {
		t.Errorf("imported %q, want CERT with its newline and WORKERS=8", data)
	}

	// A file that fails names its line and shows none of bash's error text.
	bad := filepath.Join(t.TempDir(), "bad.env")
	if err := os.WriteFile(bad, []byte("A=1\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcw+/abc=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r = plugin(t, "", "import", "--shell", app, "-f", bad)
	r.wantCode(t, 111)
	mustContain(t, "error", r.stderr, "the file stopped at line 2")
	mustNotContain(t, "output", r.stdout+r.stderr, "MIIEvQIBADANBgkq")
}
