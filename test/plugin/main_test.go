// Package plugin_test is the end-to-end harness for the datumctl-env plugin.
//
// It runs the real built binary, as a subprocess the way datumctl runs it,
// against a real Kubernetes API server (envtest). Nothing needs a Datum
// account, so it runs the same way on a laptop, on Linux CI and on Windows CI,
// and needs no secrets. Modeled on the harness in the dns plugin's test/plugin.
//
// Three things are deliberately real, because the unit tests cannot reach them:
//
//   - The binary. Exit codes, argument handling, re-executing itself for
//     import --shell, and on Windows the subprocess path run uses are all
//     properties of the built program.
//   - The API server. Label selectors, paging, merge-patch semantics, and the
//     base64 handling of Secrets are the server's behavior, which a fake
//     clientset only approximates.
//   - The credentials helper and URL shape. plugin.Token shells out, and the
//     client builds the production project control-plane URL; a proxy accepts
//     that URL and the bearer token and forwards to envtest.
//
// Tests here do not run in parallel: they share one API server and read the
// proxy's request log.
package plugin_test

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

const (
	testProject = "e2e-project"
	testOrg     = "e2e-org"
	testToken   = "e2e-bearer-token"
)

// h is the harness shared by every test in the package.
var h *harness

// harness bundles the running API server, the proxy in front of it, the built
// programs, and the fake datumctl environment.
type harness struct {
	env *envtest.Environment
	// k8s is an admin client straight to the API server, for arranging and
	// inspecting fixtures. The code under test never sees it.
	k8s kubernetes.Interface
	// proxy presents the API server at a project control-plane URL.
	proxy *controlPlaneProxy
	// binary is the built datumctl-env; child and helper are the stub programs.
	binary, child, helper string
	// apiHost is DATUM_API_HOST: the proxy's host:port.
	apiHost string
	// caFile holds the proxy's self-signed certificate, for DATUM_CA_FILE.
	caFile string
	// helperLog records the credentials helper's invocations.
	helperLog string
}

func TestMain(m *testing.M) {
	code, err := run(m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "harness setup failed: %v\n", err)
		os.Exit(1)
	}
	os.Exit(code)
}

// run performs setup, runs the suite, and tears down. It is separate from
// TestMain so deferred cleanup runs before os.Exit.
func run(m *testing.M) (int, error) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		// CI sets CI=true. There a missing API server is a broken setup, not a
		// reason to pass without running anything.
		if os.Getenv("CI") != "" {
			return 0, errors.New("KUBEBUILDER_ASSETS is not set; CI must install the envtest binaries")
		}
		fmt.Fprintln(os.Stderr, "SKIP: KUBEBUILDER_ASSETS is not set, so there is no API server to test against.\n"+
			"Install one with: go run sigs.k8s.io/controller-runtime/tools/setup-envtest@release-0.25 use 1.37.x -p path")
		return 0, nil
	}

	dir, err := os.MkdirTemp("", "datumctl-env-e2e")
	if err != nil {
		return 0, fmt.Errorf("creating temp dir: %w", err)
	}
	// Windows can hold a just-exited child's files for a moment; a leftover
	// temp dir is not worth failing the run over.
	defer func() { _ = os.RemoveAll(dir) }()

	h = &harness{}

	// 1. A real API server. The plugin only touches core ConfigMaps and
	//    Secrets, so no CRDs are needed.
	h.env = &envtest.Environment{ControlPlaneStartTimeout: 2 * time.Minute}
	cfg, err := h.env.Start()
	if err != nil {
		return 0, fmt.Errorf("starting envtest: %w", err)
	}
	defer func() { _ = h.env.Stop() }()
	h.k8s, err = kubernetes.NewForConfig(cfg)
	if err != nil {
		return 0, fmt.Errorf("building admin client: %w", err)
	}

	// 2. The proxy that makes the production URL shape testable.
	h.proxy, err = newControlPlaneProxy(cfg)
	if err != nil {
		return 0, fmt.Errorf("starting control-plane proxy: %w", err)
	}
	defer h.proxy.Close()
	h.apiHost = h.proxy.HostPort()
	h.caFile = filepath.Join(dir, "proxy-ca.pem")
	block := &pem.Block{Type: "CERTIFICATE", Bytes: h.proxy.Certificate().Raw}
	if err := os.WriteFile(h.caFile, pem.EncodeToMemory(block), 0o600); err != nil {
		return 0, fmt.Errorf("writing proxy CA: %w", err)
	}
	h.helperLog = filepath.Join(dir, "helper.log")

	// 3. The programs under test and their stubs.
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	h.binary = filepath.Join(dir, "datumctl-env"+exe)
	h.helper = filepath.Join(dir, "fakehelper"+exe)
	h.child = filepath.Join(dir, "fakechild"+exe)
	for out, pkg := range map[string]string{
		h.binary: "./cmd/datumctl-env",
		h.helper: "./test/plugin/fakehelper",
		h.child:  "./test/plugin/fakechild",
	} {
		if err := goBuild(out, pkg); err != nil {
			return 0, err
		}
	}

	return m.Run(), nil
}

// goBuild compiles pkg, relative to the repository root, to out.
func goBuild(out, pkg string) error {
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = repoRoot()
	if combined, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build %s: %w\n%s", pkg, err, combined)
	}
	return nil
}

// repoRoot resolves the module root from this file's compile-time path, so the
// harness does not depend on the working directory a test runner chooses.
func repoRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return filepath.Join("..", "..")
	}
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// pluginEnv is the environment datumctl injects into a plugin, pointed at the
// harness. It also holds variables the plugin must keep from the child: one in
// each case, since Windows treats names case-insensitively.
func pluginEnv() []string {
	env := make([]string, 0, len(os.Environ())+10)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(strings.ToUpper(name), "DATUM_") {
			env = append(env, kv)
		}
	}
	return append(env,
		"DATUM_API_HOST="+h.apiHost,
		"DATUM_PROJECT="+testProject,
		"DATUM_ORG="+testOrg,
		"DATUM_PLUGIN_API_VERSION=1",
		"DATUM_CREDENTIALS_HELPER="+h.helper,
		"DATUM_CA_FILE="+h.caFile,
		"DATUM_SESSION=leaky-session",
		"datum_lowercase=leaky",
		"FAKEHELPER_LOG="+h.helperLog,
		"FAKEHELPER_TOKEN="+testToken,
	)
}

// result is what one run of the plugin produced.
type result struct {
	stdout, stderr string
	code           int
}

// plugin runs the built binary with stdin and args and returns what it did.
// Stdin is never a terminal, so the plugin takes its non-interactive paths.
func plugin(t *testing.T, stdin string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.binary, args...)
	cmd.Env = pluginEnv()
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	r := result{stdout: out.String(), stderr: errOut.String()}
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		r.code = ee.ExitCode()
	case err != nil:
		t.Fatalf("running %s %v: %v", h.binary, args, err)
	}
	return r
}

// wantCode fails the test unless the run exited with code.
func (r result) wantCode(t *testing.T, code int) {
	t.Helper()
	if r.code != code {
		t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", r.code, code, r.stdout, r.stderr)
	}
}
