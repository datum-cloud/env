package cli

import "fmt"

// Prompter asks the user questions. Prompts go to stderr.
type Prompter interface {
	// Interactive reports whether a person can answer: stdin and stderr are
	// both terminals. When false, commands must not call the other methods.
	Interactive() bool
	// Line shows question and returns the answer without its newline.
	Line(question string) (string, error)
	// Secret shows prompt and reads a line without echoing it.
	Secret(prompt string) (string, error)
	// Confirm asks a yes/no question whose default is no. "y" or "yes"
	// (any case) is yes; anything else, including empty, is no.
	Confirm(question string) (bool, error)
}

// Scripted is a Prompter for tests. It answers from Lines, Secrets and
// Confirms in order and records every question in Asked.
type Scripted struct {
	IsInteractive bool
	Lines         []string
	Secrets       []string
	Confirms      []bool
	Asked         []string
}

func (s *Scripted) Interactive() bool { return s.IsInteractive }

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
