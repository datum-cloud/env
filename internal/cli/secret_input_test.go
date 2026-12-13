package cli

import (
	"errors"
	"io"
	"strings"
	"testing"

	"go.datum.net/env/internal/envset"
)

// chunkReader returns one chunk per Read, as a terminal in raw mode delivers
// keystrokes and pastes, then io.EOF.
type chunkReader struct {
	chunks []string
}

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.chunks[0])
	r.chunks[0] = r.chunks[0][n:]
	if r.chunks[0] == "" {
		r.chunks = r.chunks[1:]
	}
	return n, nil
}

func readChunks(chunks ...string) (string, error) {
	return readSecretInput(&chunkReader{chunks: chunks}, 64)
}

func TestReadSecretInput(t *testing.T) {
	tests := []struct {
		name   string
		chunks []string
		want   string
	}{
		{"typed then Ctrl-D", []string{"d", "u", "m", "m", "y", "\x04"}, "dummy"},
		{"Enter before Ctrl-D keeps the newline", []string{"dummy", "\r", "\x04"}, "dummy\n"},
		{"pasted lines with CR", []string{"L1\rL2\rL3\r", "\x04"}, "L1\nL2\nL3\n"},
		{"pasted lines with LF", []string{"L1\nL2\n", "\x04"}, "L1\nL2\n"},
		{"CRLF is one newline", []string{"L1\r\nL2", "\x04"}, "L1\nL2"},
		{"CRLF split across reads", []string{"L1\r", "\nL2\x04"}, "L1\nL2"},
		{"blank line kept", []string{"L1\r\rL3\x04"}, "L1\n\nL3"},
		{"Delete removes a character", []string{"dummyx\x7f\x04"}, "dummy"},
		{"Backspace removes a character", []string{"dummyx\x08\x04"}, "dummy"},
		{"Backspace removes a whole multibyte character", []string{"dummé\x7fy\x04"}, "dummy"},
		{"Backspace on empty input", []string{"\x7f\x7fdummy\x04"}, "dummy"},
		{"Ctrl-U clears only the current line", []string{"L1\rjunk\x15L2\x04"}, "L1\nL2"},
		{"Ctrl-D ends the value mid-line", []string{"dummy\x04more"}, "dummy"},
		{"Ctrl-D alone is empty", []string{"\x04"}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readChunks(tc.chunks...)
			if err != nil {
				t.Fatalf("readSecretInput: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReadSecretInputErrors(t *testing.T) {
	tests := []struct {
		name   string
		chunks []string
		want   error
	}{
		{"Ctrl-C cancels", []string{"DUMMY-VALUE", "\x03"}, errInterrupted},
		{"input ends before Ctrl-D", []string{"DUMMY-VALUE\r"}, errInputEnded},
		// The oversized value is refused only at Ctrl-D, so the rest of the
		// paste is read rather than left for the shell.
		{"too large", []string{strings.Repeat("DUMMY-VALUE ", 10), "tail", "\x04"}, errValueTooLarge},
		{"too large then Ctrl-C", []string{strings.Repeat("DUMMY-VALUE ", 10), "\x03"}, errInterrupted},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readChunks(tc.chunks...)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if strings.Contains(err.Error(), "DUMMY") {
				t.Fatalf("error %q holds the value", err)
			}
		})
	}
}

func TestReadSecretInputReadErrorPassesThrough(t *testing.T) {
	boom := errors.New("terminal gone")
	_, err := readSecretInput(readerFunc(func([]byte) (int, error) { return 0, boom }), 64)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the read error", err)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestSetSecretPromptMultilineValue(t *testing.T) {
	// A multi-line value from the prompt is stored with its newlines; the
	// newline of the Enter pressed before Ctrl-D is dropped, as for stdin.
	e := newTestEnv(t)
	e.Prompt.StdinTerminal = true
	pem := "-----BEGIN DUMMY KEY-----\n" + setTestSecret + "\n-----END DUMMY KEY-----"
	e.Prompt.Secrets = []string{pem + "\n"}
	if err := e.run("set", "--secret", "web", "TLS_KEY"); err != nil {
		t.Fatalf("set: %v", err)
	}
	if got := e.Fake.Objects[envset.Secret]["web"].Data["TLS_KEY"]; got != pem {
		t.Fatalf("stored %q, want the block without its final newline", got)
	}
	if len(e.Prompt.Asked) != 1 || !strings.Contains(e.Prompt.Asked[0], "Ctrl-D") {
		t.Fatalf("prompt = %q, want it to say Ctrl-D ends the value", e.Prompt.Asked)
	}
	e.assertNoValue(nil, setTestSecret)
}

func TestSetSecretPromptOnlyNewlineIsEmpty(t *testing.T) {
	// Enter then Ctrl-D is an empty value, which is refused.
	e := newTestEnv(t)
	e.Prompt.StdinTerminal = true
	e.Prompt.Secrets = []string{"\n"}
	err := e.run("set", "--secret", "web", "TOKEN")
	assertCode(t, err, 111)
	if !strings.Contains(err.Error(), "value is empty") {
		t.Fatalf("err = %v, want the empty-value refusal", err)
	}
	if n := len(e.Fake.Objects[envset.Secret]); n != 0 {
		t.Fatalf("secrets = %d, want 0", n)
	}
}
