package plugin_test

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	pty "github.com/aymanbagabas/go-pty"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// These tests drive the plugin the way a person at a keyboard does. The
// plugin runs attached to a pseudo-terminal: a pty on Unix, a ConPTY
// pseudo-console on Windows. It therefore sees a real terminal and takes its
// interactive paths: the name prompt, the change confirmation, the no-echo
// secret prompt, and Ctrl-C going to the child.

// console is one run of the plugin on a pseudo-terminal.
type console struct {
	t   *testing.T
	pty pty.Pty
	cmd *pty.Cmd

	mu  sync.Mutex
	out []byte
}

// startConsole starts the built plugin with args on a new pseudo-terminal.
func startConsole(t *testing.T, args ...string) *console {
	t.Helper()
	p, err := pty.New()
	if err != nil {
		t.Fatalf("creating a pseudo-terminal: %v", err)
	}
	// Wide, so no line the tests look for wraps.
	if err := p.Resize(250, 50); err != nil {
		t.Fatalf("sizing the pseudo-terminal: %v", err)
	}
	c := &console{t: t, pty: p}
	c.cmd = p.Command(h.binary, args...)
	c.cmd.Env = pluginEnv()
	if err := c.cmd.Start(); err != nil {
		_ = p.Close()
		t.Fatalf("starting the plugin on a pseudo-terminal: %v", err)
	}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := p.Read(buf)
			if n > 0 {
				c.mu.Lock()
				c.out = append(c.out, buf[:n]...)
				c.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		if c.cmd.ProcessState == nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		_ = p.Close()
	})
	return c
}

var (
	// cursorForward is CSI n C. A pseudo-console may draw a run of spaces this
	// way, so it reads as a space.
	cursorForward = regexp.MustCompile("\x1b\\[[0-9]*C")
	// escapes are the other control sequences a terminal emits: CSI, OSC, and
	// two-byte escapes.
	escapes = regexp.MustCompile(strings.Join([]string{
		"\x1b\\[[0-9;?]*[ -/]*[@-~]",         // CSI
		"\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)", // OSC
		"\x1b[()][0-9A-Za-z]",                // character set
		"\x1b[=>]",                           // keypad mode
	}, "|"))
	whitespace = regexp.MustCompile(`\s+`)
)

// normalize reduces terminal output to its text, with every run of
// whitespace, including line breaks, as one space.
func normalize(s string) string {
	s = cursorForward.ReplaceAllString(s, " ")
	s = escapes.ReplaceAllString(s, "")
	return strings.TrimSpace(whitespace.ReplaceAllString(s, " "))
}

// screen is everything the plugin has written so far, normalized.
func (c *console) screen() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return normalize(string(c.out))
}

// expect waits until the screen contains want, compared with whitespace
// normalized.
func (c *console) expect(want string) {
	c.t.Helper()
	want = normalize(want)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(c.screen(), want) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	c.t.Fatalf("the screen never showed %q; it shows:\n%s", want, c.screen())
}

// typeKeys sends keystrokes, as a person typing.
func (c *console) typeKeys(keys string) {
	c.t.Helper()
	if _, err := c.pty.Write([]byte(keys)); err != nil {
		c.t.Fatalf("typing: %v", err)
	}
}

// wait waits for the plugin to exit and returns its exit code.
func (c *console) wait() int {
	c.t.Helper()
	done := make(chan error, 1)
	go func() { done <- c.cmd.Wait() }()
	select {
	case err := <-done:
		_ = err
	case <-time.After(60 * time.Second):
		_ = c.cmd.Process.Kill()
		c.t.Fatalf("the plugin did not exit; the screen shows:\n%s", c.screen())
	}
	return c.cmd.ProcessState.ExitCode()
}

func wantExit(t *testing.T, c *console, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("exit code = %d, want %d; the screen shows:\n%s", got, want, c.screen())
	}
}

// removeApp deletes every object labelled for app when the test ends.
func removeApp(t *testing.T, app string) {
	t.Cleanup(func() {
		ctx := context.Background()
		opts := metav1.ListOptions{LabelSelector: appLabel + "=" + app}
		_ = h.k8s.CoreV1().ConfigMaps(namespace).DeleteCollection(ctx, metav1.DeleteOptions{}, opts)
		_ = h.k8s.CoreV1().Secrets(namespace).DeleteCollection(ctx, metav1.DeleteOptions{}, opts)
	})
}

// Pressing Enter at the name prompt keeps the name the person typed.
func TestConsoleEnterKeepsTypedName(t *testing.T) {
	app := newApp(t)
	c := startConsole(t, "set", app, "A=1")
	c.expect(`No app named "` + app + `". Short names collide easily.`)
	c.expect(`[N] keep "` + app + `"`)
	c.typeKeys("\r")
	wantExit(t, c, c.wait(), 0)
	c.expect("Created configmap " + app + ".")
	if got := configMap(t, app).Data["A"]; got != "1" {
		t.Fatalf("A = %q in configmap %s, want 1", got, app)
	}
}

// Typing y takes the suggested name instead.
func TestConsoleYesTakesSuggestedName(t *testing.T) {
	base := newApp(t)
	c := startConsole(t, "set", base, "A=1")
	c.expect(`No app named "` + base + `".`)
	c.expect(`instead?`)
	suggestion := regexp.MustCompile(`Use "(` + regexp.QuoteMeta(base) + `-[a-z0-9]{6})" instead\?`)
	m := suggestion.FindStringSubmatch(c.screen())
	if m == nil {
		t.Fatalf("no suggested name on the screen:\n%s", c.screen())
	}
	suggested := m[1]
	removeApp(t, suggested)
	c.typeKeys("y\r")
	wantExit(t, c, c.wait(), 0)
	c.expect("Created configmap " + suggested + ".")
	c.expect("Run it with: datumctl env " + suggested + " -- CMD")
	if got := configMap(t, suggested).Data["A"]; got != "1" {
		t.Fatalf("A = %q in configmap %s, want 1", got, suggested)
	}
}

// A secret typed at the prompt is stored and never appears on the screen.
func TestConsoleSecretIsNotEchoed(t *testing.T) {
	app := newApp(t)
	// The app exists already, so the only prompt is the secret's.
	plugin(t, "", "set", app, "PORT=1").wantCode(t, 0)
	const typed = "typed-console-s3cret"

	c := startConsole(t, "set", "--secret", app, "TOKEN")
	c.expect("TOKEN (end with Ctrl-D):")
	// Enter adds a newline to the value; Ctrl-D ends it. The final newline is
	// dropped, as for a value piped in.
	c.typeKeys(typed + "\r\x04")
	wantExit(t, c, c.wait(), 0)
	c.expect("Set 1 key in secret " + app)
	if strings.Contains(c.screen(), typed) {
		t.Fatalf("the typed secret appeared on the screen:\n%s", c.screen())
	}
	if got := string(secret(t, app).Data["TOKEN"]); got != typed {
		t.Fatalf("stored TOKEN = %q, want what was typed", got)
	}
}

// A multi-line value pasted at the prompt keeps every line, and none of it
// appears on the screen.
func TestConsoleSecretKeepsPastedLines(t *testing.T) {
	app := newApp(t)
	plugin(t, "", "set", app, "PORT=1").wantCode(t, 0)
	lines := []string{"-----BEGIN DUMMY KEY-----", "pasted-console-s3cret", "-----END DUMMY KEY-----"}

	c := startConsole(t, "set", "--secret", app, "KEY")
	c.expect("KEY (end with Ctrl-D):")
	// Terminals send a pasted newline as CR.
	c.typeKeys(strings.Join(lines, "\r") + "\r\x04")
	wantExit(t, c, c.wait(), 0)
	c.expect("Set 1 key in secret " + app)
	if strings.Contains(c.screen(), lines[1]) {
		t.Fatalf("the pasted secret appeared on the screen:\n%s", c.screen())
	}
	if got, want := string(secret(t, app).Data["KEY"]), strings.Join(lines, "\n"); got != want {
		t.Fatalf("stored KEY = %q, want %q", got, want)
	}
}

// Answering no when a change is confirmed writes nothing.
func TestConsoleDecliningAChangeWritesNothing(t *testing.T) {
	app := newApp(t)
	plugin(t, "", "set", app, "PORT=1").wantCode(t, 0)

	c := startConsole(t, "set", app, "PORT=2")
	c.expect("PORT already set in configmap " + app + ". Change it? [y/N]")
	c.typeKeys("n\r")
	wantExit(t, c, c.wait(), 0)
	c.expect("Nothing written.")
	if got := configMap(t, app).Data["PORT"]; got != "1" {
		t.Fatalf("PORT = %q after declining, want 1", got)
	}
}

// Ctrl-C while a child runs goes to the child, which decides how to exit, and
// its status comes back. On Unix run replaces the plugin with the child; on
// Windows the plugin waits for the child and ignores Ctrl-C itself.
func TestConsoleCtrlCReachesTheChild(t *testing.T) {
	app := newApp(t)
	plugin(t, "", "set", app, "A=1").wantCode(t, 0)

	c := startConsole(t, app, "--", h.child, "wait-interrupt")
	c.expect("waiting for interrupt")
	c.typeKeys("\x03")
	// 42 is the child's answer to Ctrl-C. A plugin killed by Ctrl-C would
	// exit differently, and 99 means the child never saw it.
	wantExit(t, c, c.wait(), 42)
}
