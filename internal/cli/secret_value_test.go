package cli

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// lineSource returns lines one at a time, then io.EOF.
type lineSource struct {
	lines []string
	read  int
}

func (s *lineSource) next() (string, error) {
	if s.read >= len(s.lines) {
		return "", io.EOF
	}
	s.read++
	return s.lines[s.read-1], nil
}

func TestReadValueSingleLine(t *testing.T) {
	src := &lineSource{lines: []string{"DUMMY-VALUE", "unread"}}
	got, err := readValue(src.next)
	if err != nil {
		t.Fatalf("readValue: %v", err)
	}
	if got != "DUMMY-VALUE" {
		t.Fatalf("got %q, want the first line only", got)
	}
	if src.read != 1 {
		t.Fatalf("read %d lines, want 1", src.read)
	}
}

func TestReadValuePEMBlockKeepsNewlines(t *testing.T) {
	src := &lineSource{lines: []string{
		"-----BEGIN DUMMY KEY-----",
		"DUMMY-LINE-1",
		"DUMMY-LINE-2",
		"-----END DUMMY KEY-----",
		"next-prompt-line",
	}}
	got, err := readValue(src.next)
	if err != nil {
		t.Fatalf("readValue: %v", err)
	}
	want := "-----BEGIN DUMMY KEY-----\nDUMMY-LINE-1\nDUMMY-LINE-2\n-----END DUMMY KEY-----"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// The line after END belongs to the next prompt and must not be consumed.
	if src.read != 4 {
		t.Fatalf("read %d lines, want 4 (through the END line)", src.read)
	}
}

func TestReadValuePEMBlockWithoutEndIsError(t *testing.T) {
	src := &lineSource{lines: []string{"-----BEGIN DUMMY KEY-----", "DUMMY-LINE-1"}}
	_, err := readValue(src.next)
	if err == nil {
		t.Fatal("readValue succeeded without an END line")
	}
	if got := err.Error(); got == "" || strings.Contains(got, "DUMMY") {
		t.Fatalf("error %q should say what is missing and hold no line text", got)
	}
}

func TestReadValueReadErrorPassesThrough(t *testing.T) {
	boom := errors.New("terminal gone")
	_, err := readValue(func() (string, error) { return "", boom })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the read error", err)
	}
}
