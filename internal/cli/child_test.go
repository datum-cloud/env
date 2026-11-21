package cli

import (
	"os"
	"os/exec"
	"runtime"
	"testing"

	"go.datum.net/env/internal/envset"
)

// shellCommand returns argv that runs script in the platform's command
// interpreter, with the interpreter's resolved path: sh -c on Unix, cmd /c on
// Windows.
func shellCommand(t *testing.T, unix, windows string) (string, []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		path, err := exec.LookPath("cmd")
		if err != nil {
			t.Skip("cmd not on PATH")
		}
		return path, []string{"cmd", "/c", windows}
	}
	path, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not on PATH")
	}
	return path, []string{"sh", "-c", unix}
}

func TestRunChildReturnsExitStatus(t *testing.T) {
	cases := []struct {
		want          int
		unix, windows string
	}{
		{0, "exit 0", "exit 0"},
		{7, "exit 7", "exit 7"},
		{3, `[ "$APP_KEY" = v ] && exit 3`, `if %APP_KEY%==v exit 3`},
	}
	for _, tc := range cases {
		path, argv := shellCommand(t, tc.unix, tc.windows)
		got, err := RunChild(path, argv, []string{"APP_KEY=v"})
		if err != nil {
			t.Fatalf("RunChild(%q): %v", argv, err)
		}
		if got != tc.want {
			t.Errorf("RunChild(%q) = %d, want %d", argv, got, tc.want)
		}
	}
}

func TestRunChildStartFailure(t *testing.T) {
	if _, err := RunChild("/nonexistent/program", []string{"program"}, nil); err == nil {
		t.Fatal("RunChild of a missing program returned no error")
	}
}

// TestRunRealChild runs `env web -- <interpreter>` end to end with a real
// child: the store is the fake, but the child is a real process started the
// way the platform's binary starts it (RunChild is what Windows uses). The
// child checks its own environment and reports through its exit status: 3
// means every check passed.
func TestRunRealChild(t *testing.T) {
	appPath := "/app-path"
	if runtime.GOOS == "windows" {
		appPath = `C:\app-path`
	}
	unix := `[ -z "$DATUM_SESSION" ] || exit 1; [ -z "$datum_api_host" ] || exit 1; [ "$PATH" = /app-path ] || exit 2; [ "$APP_KEY" = v ] && exit 3; exit 4`
	// No double quotes: Go escapes them as \" on the Windows command line,
	// which cmd.exe does not understand. An undefined variable is checked
	// with "if defined", since cmd leaves %UNDEFINED% unexpanded. Each if is
	// in parentheses because cmd's if takes the rest of the line, including
	// any "& next command", as its body.
	windows := `(if defined DATUM_SESSION exit 1) & (if defined datum_api_host exit 1) & (if not %PATH%==C:\app-path exit 2) & (if %APP_KEY%==v exit 3) & exit 4`
	path, argv := shellCommand(t, unix, windows)

	e := newTestEnv(t)
	e.Fake.Put(envset.ConfigMap, "web", "web", map[string]string{"APP_KEY": "v", "PATH": appPath})
	// The parent's own PATH is spelled Path on Windows. The app's PATH must
	// replace it there, and both DATUM_ spellings must be scrubbed.
	e.Environ = append(os.Environ(), "DATUM_SESSION=leak", "datum_api_host=leak")
	e.LookPath = func(string) (string, error) { return path, nil }
	code := -1
	e.Exec = func(p string, a, env []string) error {
		c, err := RunChild(p, a, env)
		code = c
		return err
	}
	if err := e.run(append([]string{"web", "--"}, argv...)...); err != nil {
		t.Fatalf("run: %v", err)
	}
	if code != 3 {
		t.Fatalf("child exit status = %d, want 3 (1: DATUM_ leaked, 2: PATH not replaced, 4: APP_KEY missing)", code)
	}
}
