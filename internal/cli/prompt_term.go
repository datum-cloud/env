package cli

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"
)

// TermPrompter is the real Prompter: it reads answers from In and writes
// prompts to ErrOut, using golang.org/x/term for terminal detection and
// no-echo input.
type TermPrompter struct {
	In     *os.File
	ErrOut *os.File

	// reader buffers In for Line, so that consecutive lines are not lost to
	// read-ahead. It is created on first use.
	reader *bufio.Reader
}

// Interactive reports whether both stdin and stderr are terminals.
func (p *TermPrompter) Interactive() bool {
	return term.IsTerminal(int(p.In.Fd())) && term.IsTerminal(int(p.ErrOut.Fd()))
}

// SecretInput reports whether stdin is a terminal, so Secret reads without
// echo even when stderr is redirected.
func (p *TermPrompter) SecretInput() bool {
	return term.IsTerminal(int(p.In.Fd()))
}

// Line writes q to ErrOut and reads one line from In, without its newline.
func (p *TermPrompter) Line(q string) (string, error) {
	if _, err := io.WriteString(p.ErrOut, q); err != nil {
		return "", err
	}
	if p.reader == nil {
		p.reader = bufio.NewReader(p.In)
	}
	line, err := p.reader.ReadString('\n')
	if err != nil {
		if errors.Is(err, io.EOF) {
			if line == "" {
				return "", errors.New("no answer (end of input)")
			}
		} else {
			return "", err
		}
	}
	line = strings.TrimSuffix(line, "\n")
	line = strings.TrimSuffix(line, "\r")
	return line, nil
}

// Secret writes prompt to ErrOut and reads a value from In with echo off, up
// to Ctrl-D. Enter adds a newline to the value instead of ending it, so a
// pasted key or certificate keeps its lines. The terminal is in raw mode while
// it reads, which works the same on Unix and Windows: Ctrl-D arrives as a byte
// rather than as end of input, and Ctrl-C cancels instead of killing the
// process with echo still off.
func (p *TermPrompter) Secret(q string) (string, error) {
	if _, err := io.WriteString(p.ErrOut, q); err != nil {
		return "", err
	}
	fd := int(p.In.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	v, err := readSecretInput(p.In, maxSecretValue+1)
	if rerr := term.Restore(fd, old); rerr != nil && err == nil {
		err = rerr
	}
	// Raw mode echoed nothing, not even Enter; end the prompt's line.
	if _, werr := io.WriteString(p.ErrOut, "\n"); werr != nil && err == nil {
		err = werr
	}
	if err != nil {
		return "", err
	}
	return v, nil
}

// Keys readSecretInput acts on. Everything else is part of the value.
const (
	keyCtrlC     = 0x03
	keyCtrlD     = 0x04
	keyBackspace = 0x08
	keyCtrlU     = 0x15
	keyDelete    = 0x7f // what Backspace sends on most terminals
)

var (
	errInterrupted   = errors.New("interrupted")
	errInputEnded    = errors.New("input ended before Ctrl-D")
	errValueTooLarge = errors.New("value is larger than 1 MiB, the Secret size limit")
)

// readSecretInput reads bytes from a terminal in raw mode up to the first
// Ctrl-D and returns them as the value. Enter (CR, LF or CRLF) is a newline in
// the value. Backspace removes the last character and Ctrl-U the current line.
// Ctrl-C cancels. A value longer than limit bytes is refused, but only once
// Ctrl-D arrives, so the rest of an oversized paste is not left for the shell.
// Errors never hold the value.
func readSecretInput(r io.Reader, limit int) (string, error) {
	var v []byte
	var buf [4096]byte
	prevCR, tooLarge := false, false
	for {
		n, err := r.Read(buf[:])
		for _, c := range buf[:n] {
			switch {
			case c == keyCtrlD:
				if tooLarge {
					return "", errValueTooLarge
				}
				return string(v), nil
			case c == keyCtrlC:
				return "", errInterrupted
			case tooLarge:
				// Keep reading to Ctrl-D, but store nothing more.
			case c == keyBackspace || c == keyDelete:
				if len(v) > 0 {
					_, size := utf8.DecodeLastRune(v)
					v = v[:len(v)-size]
				}
			case c == keyCtrlU:
				v = v[:bytes.LastIndexByte(v, '\n')+1]
			case c == '\r':
				v = append(v, '\n')
			case c == '\n':
				if !prevCR {
					v = append(v, '\n')
				}
			default:
				v = append(v, c)
			}
			prevCR = c == '\r'
			if len(v) > limit {
				tooLarge, v = true, nil
			}
		}
		if errors.Is(err, io.EOF) {
			return "", errInputEnded
		}
		if err != nil {
			return "", err
		}
	}
}

// Confirm asks question with a "[y/N]" suffix. Only "y" or "yes", in any
// case and ignoring surrounding space, is yes.
func (p *TermPrompter) Confirm(q string) (bool, error) {
	ans, err := p.Line(q + " [y/N] ")
	if err != nil {
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(ans)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}
