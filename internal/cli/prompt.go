package cli

import "fmt"

// Prompter asks the user questions. Prompts go to stderr.
type Prompter interface {
	// Interactive reports whether a person can answer: stdin and stderr are
	// both terminals. When false, commands must not call Line or Confirm.
	Interactive() bool
	// SecretInput reports whether Secret can read from a terminal without
	// echo: stdin is a terminal, whatever stderr is. A command that reads a
	// secret value from a terminal must use Secret, never plain stdin, or the
	// value is echoed as it is typed.
	SecretInput() bool
	// Line shows question and returns the answer without its newline.
	Line(question string) (string, error)
	// Secret shows prompt and reads a value without echoing it, up to Ctrl-D.
	// The value may span lines, and it ends with a newline if Enter was
	// pressed before Ctrl-D.
	Secret(prompt string) (string, error)
	// Confirm asks a yes/no question whose default is no. "y" or "yes"
	// (any case) is yes; anything else, including empty, is no.
	Confirm(question string) (bool, error)
}

// Scripted is a Prompter for tests. It answers from Lines, Secrets and
// Confirms in order and records every question in Asked.
type Scripted struct {
	IsInteractive bool
	// StdinTerminal makes SecretInput true even when IsInteractive is false,
	// as when stderr is redirected at a terminal.
	StdinTerminal bool
	Lines         []string
	Secrets       []string
	Confirms      []bool
	Asked         []string
}

func (s *Scripted) Interactive() bool { return s.IsInteractive }

func (s *Scripted) SecretInput() bool { return s.IsInteractive || s.StdinTerminal }

func (s *Scripted) Line(q string) (string, error) {
	s.Asked = append(s.Asked, q)
	if len(s.Lines) == 0 {
		return "", fmt.Errorf("scripted: no line left for %q", q)
	}
	a := s.Lines[0]
	s.Lines = s.Lines[1:]
	return a, nil
}

func (s *Scripted) Secret(p string) (string, error) {
	s.Asked = append(s.Asked, p)
	if len(s.Secrets) == 0 {
		return "", fmt.Errorf("scripted: no secret left for %q", p)
	}
	a := s.Secrets[0]
	s.Secrets = s.Secrets[1:]
	return a, nil
}

func (s *Scripted) Confirm(q string) (bool, error) {
	s.Asked = append(s.Asked, q)
	if len(s.Confirms) == 0 {
		return false, fmt.Errorf("scripted: no confirm left for %q", q)
	}
	a := s.Confirms[0]
	s.Confirms = s.Confirms[1:]
	return a, nil
}
