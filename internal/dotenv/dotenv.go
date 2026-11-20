// Package dotenv reads the two import formats: a .env file and a daemontools
// envdir. Errors never contain a value. Parse errors never contain any text from
// the file, only line numbers, because a malformed line is often a pasted
// secret.
package dotenv

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.datum.net/env/internal/envset"
)

// Entry is one KEY=VALUE line of a .env file.
type Entry struct {
	// Line is the 1-based line number.
	Line int
	Key  string
	// Value is the parsed value: quotes removed, comment stripped.
	Value string
	// Quoted is set when the value was written inside quotes, which marks an
	// empty or "=" value as deliberate.
	Quoted bool
}

// ParseLines is Parse, returning every KEY=VALUE line in file order with its
// line number and whether its value was quoted. Blank values are returned
// like any other; the caller decides what to do with them.
func ParseLines(r io.Reader) ([]Entry, error) {
	br := bufio.NewReader(r)
	var entries []Entry
	firstLine := make(map[string]int)
	lineNo := 0
	for {
		line, err := br.ReadString('\n')
		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("reading line %d: %w", lineNo+1, err)
		}
		if err == io.EOF && line == "" {
			break
		}
		lineNo++
		key, value, quoted, skip, perr := parseLine(line)
		if perr != "" {
			return nil, fmt.Errorf("line %d: %s", lineNo, perr)
		}
		if !skip {
			if first, dup := firstLine[key]; dup {
				return nil, fmt.Errorf("line %d: key already set on line %d", lineNo, first)
			}
			firstLine[key] = lineNo
			entries = append(entries, Entry{Line: lineNo, Key: key, Value: value, Quoted: quoted})
		}
		if err == io.EOF {
			break
		}
	}
	return entries, nil
}

// Parse reads .env lines:
//   - blank lines and lines whose first non-space character is '#' are skipped
//   - an optional leading "export " is dropped
//   - KEY=VALUE splits on the first '='; KEY is trimmed of spaces and must pass
//     envset.ValidKey
//   - a VALUE that starts with a single or double quote must end with the same
//     quote on the same line (multi-line values come in through --shell); the quotes are removed and nothing inside is
//     changed (no escape processing); after the closing quote only spaces or a
//     '#' comment may follow
//   - an unquoted VALUE ends at the first '#' preceded by a space or tab, and
//     is trimmed of surrounding spaces ("A=x # note" is "x"; "A=x#y" is "x#y")
//
// Every error names a line number and never the line's text: a line with no
// '=', an empty or invalid key, an unclosed quote, text after a closing quote,
// and a key already set on an earlier line.
func Parse(r io.Reader) (map[string]string, error) {
	entries, err := ParseLines(r)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		out[e.Key] = e.Value
	}
	return out, nil
}

// parseLine handles one .env line. skip is true for blank and comment lines.
// quoted is true when the value was written inside quotes. problem, when set,
// describes what is wrong without quoting the line.
func parseLine(line string) (key, value string, quoted, skip bool, problem string) {
	t := strings.TrimSpace(line)
	if t == "" || t[0] == '#' {
		return "", "", false, true, ""
	}
	if len(t) > len("export") && strings.HasPrefix(t, "export") && (t[6] == ' ' || t[6] == '\t') {
		t = strings.TrimSpace(t[len("export"):])
	}
	i := strings.IndexByte(t, '=')
	if i < 0 {
		return "", "", false, false, "missing '='"
	}
	key = strings.TrimSpace(t[:i])
	if key == "" {
		return "", "", false, false, "empty key"
	}
	if envset.ValidKey(key) != nil {
		return "", "", false, false, "invalid key name (must match [A-Za-z_][A-Za-z0-9_]* and not start with DATUM_)"
	}
	after := t[i+1:]
	raw := strings.TrimLeft(after, " \t")
	if raw != "" && raw[0] == '#' && len(raw) < len(after) {
		// "A= # note": the comment starts right after the spaces.
		return key, "", false, false, ""
	}
	if raw != "" && (raw[0] == '"' || raw[0] == '\'') {
		end := strings.IndexByte(raw[1:], raw[0])
		if end < 0 {
			return "", "", false, false, "quote is not closed on the same line (for a multi-line value, import with --shell)"
		}
		rest := strings.TrimLeft(raw[end+2:], " \t")
		if rest != "" && rest[0] != '#' {
			return "", "", false, false, "unexpected text after the closing quote"
		}
		return key, raw[1 : end+1], true, false, ""
	}
	for j := 1; j < len(raw); j++ {
		if raw[j] == '#' && (raw[j-1] == ' ' || raw[j-1] == '\t') {
			raw = raw[:j]
			break
		}
	}
	value = strings.TrimSpace(raw)
	return key, value, false, false, ""
}

// ReadEnvdir reads a daemontools envdir: each regular file whose name does not
// start with '.' is a key, and its value is the file's first line with trailing
// spaces and tabs removed. Subdirectories are skipped. An empty file is an
// error naming the file (in envdir it means "unset", which import cannot
// express).
func ReadEnvdir(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read envdir: %w", err)
	}
	out := make(map[string]string)
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("envdir file %q: %w", name, err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("envdir file %q: %w", name, err)
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("envdir file %q is empty", name)
		}
		first := data
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			first = data[:i]
		}
		out[name] = strings.TrimRight(string(first), " \t")
	}
	return out, nil
}
