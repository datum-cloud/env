package cli

import (
	"io"
	"os"
	"strings"
	"testing"
)

// pipePrompter returns a TermPrompter whose In holds input (and then EOF) and
// whose ErrOut is captured. The returned func closes the capture and returns
// what was written to ErrOut.
func pipePrompter(t *testing.T, input string) (*TermPrompter, func() string) {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inR.Close() })
	if _, err := io.WriteString(inW, input); err != nil {
		t.Fatal(err)
	}
	_ = inW.Close()

	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = errR.Close() })
	p := &TermPrompter{In: inR, ErrOut: errW}
	return p, func() string {
		_ = errW.Close()
		b, err := io.ReadAll(errR)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

func TestTermPrompterInteractiveFalseForPipes(t *testing.T) {
	p, done := pipePrompter(t, "")
	defer done()
	if p.Interactive() {
		t.Error("Interactive() = true for pipes, want false")
	}
}

func TestTermPrompterLineStripsNewlineAndWritesQuestion(t *testing.T) {
	p, done := pipePrompter(t, "hello\r\nworld\n")

	got, err := p.Line("Name: ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "hello" {
		t.Errorf("first line = %q, want %q", got, "hello")
	}
	got, err = p.Line("Next: ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "world" {
		t.Errorf("second line = %q, want %q", got, "world")
	}
	if out := done(); out != "Name: Next: " {
		t.Errorf("ErrOut = %q, want %q", out, "Name: Next: ")
	}
}

func TestTermPrompterLineAtEOFErrors(t *testing.T) {
	p, done := pipePrompter(t, "")
	defer done()
	_, err := p.Line("? ")
	if err == nil || !strings.Contains(err.Error(), "no answer (end of input)") {
		t.Errorf("Line at EOF error = %v, want \"no answer (end of input)\"", err)
	}
}

func TestTermPrompterConfirm(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"y\n", true},
		{"YES\n", true},
		{"\n", false},
		{"n\n", false},
		{"maybe\n", false},
	}
	for _, tc := range tests {
		t.Run(strings.TrimSpace(tc.input), func(t *testing.T) {
			p, done := pipePrompter(t, tc.input)
			got, err := p.Confirm("Proceed?")
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Confirm(%q) = %v, want %v", tc.input, got, tc.want)
			}
			if out := done(); out != "Proceed? [y/N] " {
				t.Errorf("ErrOut = %q, want %q", out, "Proceed? [y/N] ")
			}
		})
	}
}
