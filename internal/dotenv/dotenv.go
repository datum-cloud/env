// Package dotenv reads the two import formats: a .env file and a daemontools
// envdir. It does not validate key names or values; callers run them through
// envset.ValidKey and envset.ValidValue. Errors never contain a value.
package dotenv

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Parse reads .env lines:
//   - blank lines and lines whose first non-space character is '#' are skipped
//   - an optional leading "export " is dropped
//   - KEY=VALUE splits on the first '='; KEY is trimmed of spaces
//   - VALUE is trimmed of surrounding spaces; if it is wrapped in matching
//     single or double quotes, the quotes are removed and nothing else is
//     changed (no escape processing)
//   - a line with no '=' is an error naming the line number
//   - a key appearing twice is an error naming the key
func Parse(r io.Reader) (map[string]string, error) {
	br := bufio.NewReader(r)
	out := make(map[string]string)
	lineNo := 0
	for {
		line, err := br.ReadString('\n')
		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("read env file: %w", err)
		}
		if err == io.EOF && line == "" {
			break
		}
		lineNo++
		key, value, skip, perr := parseLine(line, lineNo)
		if perr != nil {
			return nil, perr
		}
		if !skip {
			if _, dup := out[key]; dup {
				return nil, fmt.Errorf("duplicate key %q", key)
			}
			out[key] = value
		}
		if err == io.EOF {
			break
		}
	}
	return out, nil
}

// parseLine handles one .env line. skip is true for blank and comment lines.
func parseLine(line string, lineNo int) (key, value string, skip bool, err error) {
	t := strings.TrimSpace(line)
	if t == "" || t[0] == '#' {
		return "", "", true, nil
	}
	if len(t) > len("export") && strings.HasPrefix(t, "export") && (t[6] == ' ' || t[6] == '\t') {
		t = strings.TrimSpace(t[len("export"):])
	}
	i := strings.IndexByte(t, '=')
	if i < 0 {
		return "", "", false, fmt.Errorf("line %d: missing '='", lineNo)
	}
	key = strings.TrimSpace(t[:i])
	if key == "" {
		return "", "", false, fmt.Errorf("line %d: empty key", lineNo)
	}
	value = strings.TrimSpace(t[i+1:])
	if n := len(value); n >= 2 && (value[0] == '"' || value[0] == '\'') && value[n-1] == value[0] {
		value = value[1 : n-1]
	}
	return key, value, false, nil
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
