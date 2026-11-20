package dotenv

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

// marker is a value that must never appear in any error text.
const marker = "s3cr3t-VALUE"

func TestParse(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  map[string]string
	}{
		{name: "empty input", input: "", want: map[string]string{}},
		{
			name:  "blank and comment lines skipped",
			input: "\n# comment\n   # indented comment\n \t \nA=1\n",
			want:  map[string]string{"A": "1"},
		},
		{
			name:  "export prefix dropped",
			input: "export A=1\n  export\tB=2\n",
			want:  map[string]string{"A": "1", "B": "2"},
		},
		{
			name:  "export without space is part of the key",
			input: "exportA=1\n",
			want:  map[string]string{"exportA": "1"},
		},
		{
			name:  "splits on first equals sign",
			input: "A=b=c=d\n",
			want:  map[string]string{"A": "b=c=d"},
		},
		{
			name:  "key and value trimmed of spaces",
			input: "  A  =  v  \n",
			want:  map[string]string{"A": "v"},
		},
		{
			name:  "empty value",
			input: "A=\nB=  \n",
			want:  map[string]string{"A": "", "B": ""},
		},
		{
			name:  "double quotes removed",
			input: `A="x y"` + "\n",
			want:  map[string]string{"A": "x y"},
		},
		{
			name:  "single quotes removed",
			input: "A='x y'\n",
			want:  map[string]string{"A": "x y"},
		},
		{
			name:  "empty quoted value",
			input: `A=""` + "\n" + "B=''\n",
			want:  map[string]string{"A": "", "B": ""},
		},
		{
			name:  "quotes trimmed only after surrounding spaces",
			input: `A= "x" ` + "\n",
			want:  map[string]string{"A": "x"},
		},
		{
			name:  "inner spaces in quotes kept",
			input: `A=" x "` + "\n",
			want:  map[string]string{"A": " x "},
		},
		{
			name:  "nested quotes only outer layer removed",
			input: `A="'x'"` + "\n",
			want:  map[string]string{"A": "'x'"},
		},
		{
			name:  "no escape processing",
			input: `A="a\nb\tc"` + "\n",
			want:  map[string]string{"A": `a\nb\tc`},
		},
		{
			name:  "CRLF line endings",
			input: "A=1\r\nB=\"2\"\r\n",
			want:  map[string]string{"A": "1", "B": "2"},
		},
		{
			name:  "last line without newline",
			input: "A=1\nB=2",
			want:  map[string]string{"A": "1", "B": "2"},
		},
		{
			name:  "comment after space ends an unquoted value",
			input: "A=x # note\nB=y\t# tab note\n",
			want:  map[string]string{"A": "x", "B": "y"},
		},
		{
			name:  "hash without space before it is part of the value",
			input: "A=x#y\nB=#z\n",
			want:  map[string]string{"A": "x#y", "B": "#z"},
		},
		{
			name:  "quoted empty value accepts an encoded-looking key",
			input: "c2VjcmV0LWJhc2U2NC1ib2R5PT0=\"\"\n",
			want:  map[string]string{"c2VjcmV0LWJhc2U2NC1ib2R5PT0": ""},
		},
		{
			name:  "unquoted empty value with an encoded-looking key is accepted",
			input: "c2VjcmV0LWJhc2U2NC1ib2R5PT0=\n",
			want:  map[string]string{"c2VjcmV0LWJhc2U2NC1ib2R5PT0": ""},
		},
		{
			name:  "bare base64 line after another line is a key with empty value",
			input: "A=1\nc2VjcmV0LWJhc2U2NC1ib2R5PT0=\n",
			want:  map[string]string{"A": "1", "c2VjcmV0LWJhc2U2NC1ib2R5PT0": ""},
		},
		{
			name:  "key ending in == gives an equals-sign value",
			input: "abc==\n",
			want:  map[string]string{"abc": "="},
		},
		{
			name:  "comment right after the equals gives an empty value",
			input: "A= # note\n",
			want:  map[string]string{"A": ""},
		},
		{
			name:  "hash inside quotes is kept and a comment may follow",
			input: `A="x # y" # note` + "\n" + `B='p#q'` + "\n",
			want:  map[string]string{"A": "x # y", "B": "p#q"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tt.input))
			if err != nil {
				t.Fatalf("Parse error: %v", err)
			}
			if got == nil {
				t.Fatalf("Parse returned nil map, want non-nil")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Parse = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{name: "missing equals on line 1", input: "BAD\n", wantErr: "line 1: missing '='"},
		{name: "missing equals counts blank and comment lines", input: "A=1\n\n# c\nBAD\n", wantErr: "line 4: missing '='"},
		{name: "export with no equals", input: "export FOO\n", wantErr: "line 1: missing '='"},
		{name: "empty key", input: "=x\n", wantErr: "line 1: empty key"},
		{name: "empty key after trim", input: "A=1\n   =x\n", wantErr: "line 2: empty key"},
		{name: "empty key after export", input: "export =x\n", wantErr: "line 1: empty key"},
		{name: "duplicate key", input: "A=1\nA=2\n", wantErr: "line 2: key already set on line 1"},
		{name: "duplicate key with different spacing", input: "A=1\n\n  A  = 2\n", wantErr: "line 3: key already set on line 1"},
		{name: "duplicate key via export", input: "A=1\nexport A=2\n", wantErr: "line 2: key already set on line 1"},
		{name: "invalid key", input: "A=1\n1BAD=x\n", wantErr: "line 2: invalid key name (must match [A-Za-z_][A-Za-z0-9_]* and not start with DATUM_)"},
		{name: "reserved key", input: "DATUM_X=1\n", wantErr: "line 1: invalid key name (must match [A-Za-z_][A-Za-z0-9_]* and not start with DATUM_)"},
		{name: "unclosed double quote", input: `A="x` + "\n", wantErr: "line 1: quote is not closed on the same line (for a multi-line value, import with --shell)"},
		{name: "unclosed single quote", input: `A='x"` + "\n", wantErr: "line 1: quote is not closed on the same line (for a multi-line value, import with --shell)"},
		{name: "lone quote", input: `A="` + "\n", wantErr: "line 1: quote is not closed on the same line (for a multi-line value, import with --shell)"},
		{name: "text after closing quote", input: `A="a\"c"` + "\n", wantErr: "line 1: unexpected text after the closing quote"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tt.input))
			if err == nil {
				t.Fatalf("Parse = %q, want error %q", got, tt.wantErr)
			}
			if err.Error() != tt.wantErr {
				t.Errorf("Parse error = %q, want %q", err.Error(), tt.wantErr)
			}
			if got != nil {
				t.Errorf("Parse returned a map with an error: %q", got)
			}
		})
	}
}

// TestParseNoValueInErrors checks that no error text includes a value.
func TestParseReaderError(t *testing.T) {
	got, err := Parse(iotest.ErrReader(errors.New("boom")))
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Parse error = %v, want one wrapping boom", err)
	}
	if got != nil {
		t.Errorf("Parse returned a map with an error: %q", got)
	}
}

func TestParseNoValueInErrors(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "duplicate key whose value is the marker", input: "A=" + marker + "\nA=" + marker + "\n"},
		{name: "duplicate key with marker in second value", input: "A=x\nA=" + marker + "\n"},
		{name: "missing equals on a line holding the marker", input: "A=1\n" + marker + "\n"},
		{name: "empty key with marker value", input: "=" + marker + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tt.input))
			if err == nil {
				t.Fatalf("Parse returned no error")
			}
			if strings.Contains(err.Error(), marker) {
				t.Errorf("error leaks value: %q", err.Error())
			}
		})
	}
}

// writeEnvdir creates a directory holding the given files (name -> content).
// Names containing a slash are not supported; use the subdirs list instead.
func writeEnvdir(t *testing.T, files map[string]string, subdirs ...string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, sub := range subdirs {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReadEnvdir(t *testing.T) {
	dir := writeEnvdir(t, map[string]string{
		"FIRST_LINE":   "abc\nmore",
		"NO_NEWLINE":   "abc",
		"TRAILING":     "x \t ",
		"LEADING":      "  lead",
		"INTERNAL":     "a b\tc",
		"TRAILING_NL":  "val\n",
		".hidden":      "h",
		".DATUM_TOKEN": "secret",
	}, "subdir")
	// A file inside the subdirectory must not be read as a key.
	if err := os.WriteFile(filepath.Join(dir, "subdir", "INSIDE"), []byte("i"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ReadEnvdir(dir)
	if err != nil {
		t.Fatalf("ReadEnvdir error: %v", err)
	}
	want := map[string]string{
		"FIRST_LINE":  "abc",
		"NO_NEWLINE":  "abc",
		"TRAILING":    "x",
		"LEADING":     "  lead",
		"INTERNAL":    "a b\tc",
		"TRAILING_NL": "val",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadEnvdir = %q, want %q", got, want)
	}
}

func TestReadEnvdirEmptyDir(t *testing.T) {
	got, err := ReadEnvdir(t.TempDir())
	if err != nil {
		t.Fatalf("ReadEnvdir error: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("ReadEnvdir = %v, want empty non-nil map", got)
	}
}

func TestReadEnvdirErrors(t *testing.T) {
	t.Run("empty file", func(t *testing.T) {
		dir := writeEnvdir(t, map[string]string{"A": "ok", "EMPTY": ""})
		_, err := ReadEnvdir(dir)
		want := `envdir file "EMPTY" is empty`
		if err == nil || err.Error() != want {
			t.Fatalf("ReadEnvdir error = %v, want %q", err, want)
		}
	})
	t.Run("missing directory", func(t *testing.T) {
		_, err := ReadEnvdir(filepath.Join(t.TempDir(), "nope"))
		if err == nil {
			t.Fatal("ReadEnvdir on missing dir returned no error")
		}
	})
	t.Run("dangling symlink names the file", func(t *testing.T) {
		dir := writeEnvdir(t, nil)
		if err := os.Symlink(filepath.Join(dir, "missing-target"), filepath.Join(dir, "LINK")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		_, err := ReadEnvdir(dir)
		if err == nil || !strings.Contains(err.Error(), `envdir file "LINK"`) {
			t.Fatalf("ReadEnvdir error = %v, want one naming LINK", err)
		}
	})
}

// TestReadEnvdirNoValueInErrors checks that an empty-file error never includes
// the contents of any other file in the directory.
func TestReadEnvdirNoValueInErrors(t *testing.T) {
	dir := writeEnvdir(t, map[string]string{"GOOD": marker, "EMPTY": ""})
	_, err := ReadEnvdir(dir)
	if err == nil {
		t.Fatal("ReadEnvdir returned no error")
	}
	if strings.Contains(err.Error(), marker) {
		t.Errorf("error leaks value: %q", err.Error())
	}
}

func TestParseLines(t *testing.T) {
	t.Run("line numbers count blank and comment lines", func(t *testing.T) {
		input := "# head\n\nA=1\n  # c\nB=\"x\"\n\nC=2\n"
		got, err := ParseLines(strings.NewReader(input))
		if err != nil {
			t.Fatalf("ParseLines error: %v", err)
		}
		want := []Entry{
			{Line: 3, Key: "A", Value: "1"},
			{Line: 5, Key: "B", Value: "x", Quoted: true},
			{Line: 7, Key: "C", Value: "2"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ParseLines = %+v, want %+v", got, want)
		}
	})
	t.Run("quoted flag and values", func(t *testing.T) {
		input := "A=\"x\"\nB='y'\nC=\"\"\nD=x\nE=\nF==\n"
		got, err := ParseLines(strings.NewReader(input))
		if err != nil {
			t.Fatalf("ParseLines error: %v", err)
		}
		want := []Entry{
			{Line: 1, Key: "A", Value: "x", Quoted: true},
			{Line: 2, Key: "B", Value: "y", Quoted: true},
			{Line: 3, Key: "C", Value: "", Quoted: true},
			{Line: 4, Key: "D", Value: "x", Quoted: false},
			{Line: 5, Key: "E", Value: "", Quoted: false},
			{Line: 6, Key: "F", Value: "=", Quoted: false},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ParseLines = %+v, want %+v", got, want)
		}
	})
	t.Run("file order is kept", func(t *testing.T) {
		got, err := ParseLines(strings.NewReader("Z=1\nA=2\nM=3\n"))
		if err != nil {
			t.Fatalf("ParseLines error: %v", err)
		}
		keys := make([]string, 0, len(got))
		for _, e := range got {
			keys = append(keys, e.Key)
		}
		if want := []string{"Z", "A", "M"}; !reflect.DeepEqual(keys, want) {
			t.Errorf("keys = %v, want %v", keys, want)
		}
	})
	t.Run("agrees with Parse on a multi-line input", func(t *testing.T) {
		input := "# top\nexport A=1\n\nB=\"two words\" # note\nC='q#x'\nD=\nE=\"\"\nF=a=b\nc2VjcmV0LWJhc2U2NC1ib2R5PT0=\nG=x # c\n"
		entries, err := ParseLines(strings.NewReader(input))
		if err != nil {
			t.Fatalf("ParseLines error: %v", err)
		}
		m, err := Parse(strings.NewReader(input))
		if err != nil {
			t.Fatalf("Parse error: %v", err)
		}
		fromEntries := make(map[string]string)
		for _, e := range entries {
			fromEntries[e.Key] = e.Value
		}
		if !reflect.DeepEqual(fromEntries, m) {
			t.Errorf("map from ParseLines = %q, Parse = %q", fromEntries, m)
		}
	})
	t.Run("errors match Parse", func(t *testing.T) {
		inputs := []string{
			"BAD\n",
			"A=1\nA=2\n",
			"A=\"x\n",
			"A=\"a\"x\n",
			"=x\n",
			"DATUM_X=1\n",
		}
		for _, input := range inputs {
			_, perr := Parse(strings.NewReader(input))
			entries, lerr := ParseLines(strings.NewReader(input))
			if perr == nil || lerr == nil {
				t.Fatalf("input %q: Parse err = %v, ParseLines err = %v; want both errors", input, perr, lerr)
			}
			if lerr.Error() != perr.Error() {
				t.Errorf("input %q: ParseLines error = %q, Parse error = %q", input, lerr, perr)
			}
			if entries != nil {
				t.Errorf("input %q: ParseLines returned entries with an error: %+v", input, entries)
			}
		}
	})
}

// A malformed line is often a pasted secret, so no Parse error may contain any
// text from the line: not the key, not the value, not a fragment of either.
func TestParseErrorsContainNoLineText(t *testing.T) {
	const b64 = "MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC"
	cases := []struct {
		name, input, secret string
	}{
		{"pasted key line with padding", "A=1\n" + b64 + "+/abc=\n", b64},
		{"pasted key line without padding", b64 + "+/abc\n", b64},
		{"multi-line quoted PEM", "TLS_KEY=\"-----BEGIN PRIVATE KEY-----\n" + b64 + "+/abc=\n-----END PRIVATE KEY-----\"\n", "BEGIN PRIVATE KEY"},
		{"invalid key holding the secret", b64 + "+=x\n", b64},
		{"duplicate secret-looking key", "c2VjcmV0=1\nc2VjcmV0=2\n", "c2VjcmV0"},
		{"text after quote", `A="ok"` + b64 + "\n", b64},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tc.input))
			if err == nil {
				t.Fatal("Parse succeeded, want an error")
			}
			if strings.Contains(err.Error(), tc.secret) {
				t.Fatalf("error contains line text %q: %v", tc.secret, err)
			}
			if !strings.HasPrefix(err.Error(), "line ") {
				t.Fatalf("error does not start with a line number: %v", err)
			}
		})
	}
}
