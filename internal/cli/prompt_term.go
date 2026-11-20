package cli

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"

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

// Secret writes prompt to ErrOut and reads a line from In with echo off.
func (p *TermPrompter) Secret(q string) (string, error) {
	if _, err := io.WriteString(p.ErrOut, q); err != nil {
		return "", err
	}
	b, err := term.ReadPassword(int(p.In.Fd()))
	if _, werr := io.WriteString(p.ErrOut, "\n"); werr != nil && err == nil {
		err = werr
	}
	if err != nil {
		return "", err
	}
	return string(b), nil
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
