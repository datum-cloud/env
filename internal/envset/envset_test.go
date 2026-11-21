package envset

import (
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// marker is a value that must never appear in any error text.
const marker = "s3cr3t-VALUE"

func TestCollisionErrorError(t *testing.T) {
	tests := []struct {
		name string
		err  CollisionError
		want string
	}{
		{
			name: "two holders",
			err:  CollisionError{Key: "FOO", Holders: []string{"configmap web", "secret web"}},
			want: "FOO is set in more than one object: configmap web, secret web",
		},
		{
			name: "three holders",
			err:  CollisionError{Key: "K", Holders: []string{"configmap a", "configmap b", "secret a"}},
			want: "K is set in more than one object: configmap a, configmap b, secret a",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidKey(t *testing.T) {
	tests := []struct {
		key     string
		wantErr string // "" means valid
	}{
		{key: "FOO", wantErr: ""},
		{key: "_x1", wantErr: ""},
		{key: "a", wantErr: ""},
		{key: "datum_x", wantErr: `invalid key "datum_x": DATUM_* keys are reserved`}, // any case: Windows names ignore case
		{key: "DATUM", wantErr: ""},    // no trailing underscore, not reserved
		{key: "DATUMX_Y", wantErr: ""}, // not the DATUM_ prefix
		{key: "", wantErr: `invalid key "": must match [A-Za-z_][A-Za-z0-9_]*`},
		{key: "1X", wantErr: `invalid key "1X": must match [A-Za-z_][A-Za-z0-9_]*`},
		{key: "A-B", wantErr: `invalid key "A-B": must match [A-Za-z_][A-Za-z0-9_]*`},
		{key: "A.B", wantErr: `invalid key "A.B": must match [A-Za-z_][A-Za-z0-9_]*`},
		{key: "FOO\n", wantErr: `invalid key "FOO\n": must match [A-Za-z_][A-Za-z0-9_]*`},
		{key: "FOO=BAR", wantErr: `invalid key "FOO=BAR": must match [A-Za-z_][A-Za-z0-9_]*`},
		{key: "é", wantErr: `invalid key "é": must match [A-Za-z_][A-Za-z0-9_]*`},
		{key: "DATUM_X", wantErr: `invalid key "DATUM_X": DATUM_* keys are reserved`},
		{key: "DATUM_", wantErr: `invalid key "DATUM_": DATUM_* keys are reserved`},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			err := ValidKey(tt.key)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidKey(%q) = %v, want nil", tt.key, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidKey(%q) = nil, want %q", tt.key, tt.wantErr)
			}
			if err.Error() != tt.wantErr {
				t.Errorf("ValidKey(%q) = %q, want %q", tt.key, err.Error(), tt.wantErr)
			}
		})
	}
}

func TestValidValue(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr string
	}{
		{name: "empty", value: "", wantErr: ""},
		{name: "plain", value: "hello world", wantErr: ""},
		{name: "spaces and tabs", value: " \tx\t ", wantErr: ""},
		{name: "equals and quotes", value: `a="b"='c'`, wantErr: ""},
		{name: "LF allowed", value: "a\nb", wantErr: ""},
		{name: "CR allowed", value: "a\rb", wantErr: ""},
		{name: "CRLF allowed", value: "a\r\nb", wantErr: ""},
		{name: "PEM block allowed", value: "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n", wantErr: ""},
		{name: "NUL", value: "a\x00b", wantErr: "value contains a NUL byte"},
		{name: "NUL in a multi-line value", value: "a\x00\nb", wantErr: "value contains a NUL byte"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidValue(tt.value)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidValue = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidValue = nil, want %q", tt.wantErr)
			}
			if err.Error() != tt.wantErr {
				t.Errorf("ValidValue error = %q, want %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestSort(t *testing.T) {
	in := []Source{
		{Kind: Secret, Name: "b"},
		{Kind: ConfigMap, Name: "b"},
		{Kind: Secret, Name: "a"},
		{Kind: ConfigMap, Name: "a"},
	}
	before := make([]Source, len(in))
	copy(before, in)

	got := Sort(in)
	want := []Source{
		{Kind: ConfigMap, Name: "a"},
		{Kind: ConfigMap, Name: "b"},
		{Kind: Secret, Name: "a"},
		{Kind: Secret, Name: "b"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Sort = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(in, before) {
		t.Errorf("Sort modified its input: got %v, want %v", in, before)
	}
	if len(Sort(nil)) != 0 {
		t.Errorf("Sort(nil) should be empty")
	}
}

func TestHolder(t *testing.T) {
	sources := []Source{
		{Kind: Secret, Name: "web", Data: map[string]string{"FOO": "1"}},
		{Kind: ConfigMap, Name: "web", Data: map[string]string{"FOO": "2", "BAR": "3"}},
		{Kind: ConfigMap, Name: "api", Data: map[string]string{"BAZ": "4"}},
	}
	tests := []struct {
		name     string
		key      string
		skipKind Kind
		skipName string
		want     string
	}{
		{name: "first in sort order wins", key: "FOO", want: "configmap web"},
		{name: "skip first holder", key: "FOO", skipKind: ConfigMap, skipName: "web", want: "secret web"},
		{name: "skip only matches kind and name", key: "FOO", skipKind: Secret, skipName: "api", want: "configmap web"},
		{name: "only holder is skipped", key: "BAR", skipKind: ConfigMap, skipName: "web", want: ""},
		{name: "absent key", key: "NOPE", want: ""},
		{name: "key in another source", key: "BAZ", skipKind: ConfigMap, skipName: "web", want: "configmap api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Holder(sources, tt.key, tt.skipKind, tt.skipName); got != tt.want {
				t.Errorf("Holder = %q, want %q", got, tt.want)
			}
		})
	}
	if got := Holder(nil, "FOO", "", ""); got != "" {
		t.Errorf("Holder(nil) = %q, want empty", got)
	}
}

func TestSourceLabel(t *testing.T) {
	if got := (Source{Kind: ConfigMap, Name: "web"}).Label(); got != "configmap web" {
		t.Errorf("Label = %q", got)
	}
	if got := (Source{Kind: Secret, Name: "web"}).Label(); got != "secret web" {
		t.Errorf("Label = %q", got)
	}
}

func TestAssemble(t *testing.T) {
	tests := []struct {
		name    string
		sources []Source
		want    map[string]string
		wantErr string
	}{
		{
			name: "empty source list",
			want: map[string]string{},
		},
		{
			name:    "nil source list",
			sources: nil,
			want:    map[string]string{},
		},
		{
			name: "merges configmap and secret",
			sources: []Source{
				{Kind: Secret, Name: "web", Data: map[string]string{"B": "2"}},
				{Kind: ConfigMap, Name: "web", Data: map[string]string{"A": "1"}},
			},
			want: map[string]string{"A": "1", "B": "2"},
		},
		{
			name: "empty value is allowed",
			sources: []Source{
				{Kind: ConfigMap, Name: "web", Data: map[string]string{"A": ""}},
			},
			want: map[string]string{"A": ""},
		},
		{
			name: "invalid key",
			sources: []Source{
				{Kind: ConfigMap, Name: "web", Data: map[string]string{"1X": "v"}},
			},
			wantErr: `configmap web: invalid key "1X": must match [A-Za-z_][A-Za-z0-9_]*`,
		},
		{
			name: "reserved key in secret",
			sources: []Source{
				{Kind: Secret, Name: "s", Data: map[string]string{"DATUM_X": "v"}},
			},
			wantErr: `secret s: invalid key "DATUM_X": DATUM_* keys are reserved`,
		},
		{
			name: "invalid value",
			sources: []Source{
				{Kind: ConfigMap, Name: "web", Data: map[string]string{"FOO": "a\x00b"}},
			},
			wantErr: "FOO in configmap web: value contains a NUL byte",
		},
		{
			name: "NUL value",
			sources: []Source{
				{Kind: Secret, Name: "web", Data: map[string]string{"FOO": "a\x00b"}},
			},
			wantErr: "FOO in secret web: value contains a NUL byte",
		},
		{
			name: "collision with equal values",
			sources: []Source{
				{Kind: ConfigMap, Name: "web", Data: map[string]string{"FOO": "bar"}},
				{Kind: Secret, Name: "web", Data: map[string]string{"FOO": "bar"}},
			},
			wantErr: "FOO is set in more than one object: configmap web, secret web",
		},
		{
			name: "collision with different values",
			sources: []Source{
				{Kind: ConfigMap, Name: "web", Data: map[string]string{"FOO": "bar"}},
				{Kind: Secret, Name: "web", Data: map[string]string{"FOO": "baz"}},
			},
			wantErr: "FOO is set in more than one object: configmap web, secret web",
		},
		{
			name: "collision holders listed in sort order",
			sources: []Source{
				{Kind: ConfigMap, Name: "b", Data: map[string]string{"K": "1"}},
				{Kind: ConfigMap, Name: "a", Data: map[string]string{"K": "1"}},
				{Kind: Secret, Name: "a", Data: map[string]string{"K": "1"}},
			},
			wantErr: "K is set in more than one object: configmap a, configmap b, secret a",
		},
		{
			name: "first problem in sort order wins",
			sources: []Source{
				{Kind: Secret, Name: "a", Data: map[string]string{"BAD-KEY": "v"}},
				{Kind: ConfigMap, Name: "z", Data: map[string]string{"1X": "v"}},
			},
			wantErr: `configmap z: invalid key "1X": must match [A-Za-z_][A-Za-z0-9_]*`,
		},
		{
			name: "keys checked in sorted order within a source",
			sources: []Source{
				{Kind: ConfigMap, Name: "web", Data: map[string]string{"Z": "a\x00b", "A": "x\ny", "M": "1 2\x00"}},
			},
			wantErr: "M in configmap web: value contains a NUL byte",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Assemble(tt.sources)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Assemble error: %v", err)
				}
				if got == nil {
					t.Fatalf("Assemble returned nil map, want non-nil")
				}
				if !reflect.DeepEqual(got, tt.want) {
					t.Errorf("Assemble = %v, want %v", got, tt.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("Assemble = %v, want error %q", got, tt.wantErr)
			}
			if err.Error() != tt.wantErr {
				t.Errorf("Assemble error = %q, want %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestAssembleCollisionType(t *testing.T) {
	_, err := Assemble([]Source{
		{Kind: Secret, Name: "web", Data: map[string]string{"FOO": "x"}},
		{Kind: ConfigMap, Name: "web", Data: map[string]string{"FOO": "x"}},
	})
	var ce *CollisionError
	if !errors.As(err, &ce) {
		t.Fatalf("error %v is not a *CollisionError", err)
	}
	if ce.Key != "FOO" {
		t.Errorf("Key = %q, want FOO", ce.Key)
	}
	want := []string{"configmap web", "secret web"}
	if !reflect.DeepEqual(ce.Holders, want) {
		t.Errorf("Holders = %v, want %v", ce.Holders, want)
	}
}

func TestAssembleDoesNotModifyInput(t *testing.T) {
	sources := []Source{
		{Kind: Secret, Name: "web", Data: map[string]string{"B": "2"}},
		{Kind: ConfigMap, Name: "web", Data: map[string]string{"A": "1"}},
	}
	if _, err := Assemble(sources); err != nil {
		t.Fatal(err)
	}
	if sources[0].Kind != Secret || sources[1].Kind != ConfigMap {
		t.Errorf("Assemble reordered its input slice")
	}
}

func TestScrub(t *testing.T) {
	tests := []struct {
		name    string
		environ []string
		want    []string
	}{
		{
			name:    "nil",
			environ: nil,
			want:    []string{},
		},
		{
			name:    "removes DATUM_ keys and keeps order",
			environ: []string{"PATH=/bin", "DATUM_TOKEN=x", "HOME=/h", "DATUM_PROJECT=p", "FOO=DATUM_X"},
			want:    []string{"PATH=/bin", "HOME=/h", "FOO=DATUM_X"},
		},
		{
			name:    "prefix must start the key, in any case",
			environ: []string{"XDATUM_A=1", "datum_a=1", "DATUMA=1"},
			want:    []string{"XDATUM_A=1", "DATUMA=1"},
		},
		{
			name:    "entry without = that is reserved is removed",
			environ: []string{"DATUM_BARE", "OTHER"},
			want:    []string{"OTHER"},
		},
		{
			name:    "empty value with DATUM_ key is removed",
			environ: []string{"DATUM_=", "DATUM_E="},
			want:    []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Scrub(tt.environ)
			if got == nil {
				t.Fatalf("Scrub returned nil, want non-nil")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Scrub = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMerge(t *testing.T) {
	tests := []struct {
		name    string
		environ []string
		vars    map[string]string
		want    []string
	}{
		{
			name: "nil inputs",
			want: []string{},
		},
		{
			name:    "sorted by key, one entry per key",
			environ: []string{"ZED=1", "ALPHA=2"},
			vars:    map[string]string{"MID": "3"},
			want:    []string{"ALPHA=2", "MID=3", "ZED=1"},
		},
		{
			name:    "vars replace environ keys",
			environ: []string{"A=old", "B=keep"},
			vars:    map[string]string{"A": "new"},
			want:    []string{"A=new", "B=keep"},
		},
		{
			name:    "last duplicate in environ wins before overlay",
			environ: []string{"A=first", "B=1", "A=last"},
			want:    []string{"A=last", "B=1"},
		},
		{
			name:    "overlay beats duplicate in environ",
			environ: []string{"A=first", "A=last"},
			vars:    map[string]string{"A": "over"},
			want:    []string{"A=over"},
		},
		{
			name:    "DATUM_ keys from environ are dropped",
			environ: []string{"DATUM_TOKEN=secret", "PATH=/bin"},
			vars:    map[string]string{"A": "1"},
			want:    []string{"A=1", "PATH=/bin"},
		},
		{
			name:    "environ entry without = is dropped",
			environ: []string{"NOEQ", "A=1"},
			want:    []string{"A=1"},
		},
		{
			name:    "value keeps later equals signs",
			environ: []string{"E=a=b=c"},
			want:    []string{"E=a=b=c"},
		},
		{
			name:    "empty value",
			environ: []string{"E="},
			want:    []string{"E="},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Merge(tt.environ, tt.vars, false)
			if got == nil {
				t.Fatalf("Merge returned nil, want non-nil")
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Merge = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestNoValueInErrors builds inputs whose values contain the marker and checks
// that no returned error text includes it.
func TestNoValueInErrors(t *testing.T) {
	tests := []struct {
		name    string
		sources []Source
	}{
		{
			name: "NUL value",
			sources: []Source{
				{Kind: Secret, Name: "web", Data: map[string]string{"FOO": marker + "\x00x"}},
			},
		},
		{
			name: "collision where both values are the marker",
			sources: []Source{
				{Kind: ConfigMap, Name: "web", Data: map[string]string{"FOO": marker}},
				{Kind: Secret, Name: "web", Data: map[string]string{"FOO": marker}},
			},
		},
		{
			name: "collision where one value is multi-line marker",
			sources: []Source{
				{Kind: ConfigMap, Name: "web", Data: map[string]string{"FOO": marker + "\n"}},
				{Kind: ConfigMap, Name: "api", Data: map[string]string{"FOO": marker}},
			},
		},
		{
			name: "invalid key with marker value",
			sources: []Source{
				{Kind: ConfigMap, Name: "web", Data: map[string]string{"1X": marker}},
			},
		},
		{
			name: "reserved key with marker value",
			sources: []Source{
				{Kind: Secret, Name: "web", Data: map[string]string{"DATUM_X": marker}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Assemble(tt.sources)
			if err == nil {
				t.Fatalf("Assemble returned no error")
			}
			if strings.Contains(err.Error(), marker) {
				t.Errorf("error leaks value: %q", err.Error())
			}
		})
	}

	if err := ValidValue(marker + "\x00"); err == nil || strings.Contains(err.Error(), marker) {
		t.Errorf("ValidValue error leaks value: %v", err)
	}
}

func TestBlank(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{name: "empty", value: "", want: true},
		{name: "one equals", value: "=", want: true},
		{name: "two equals", value: "==", want: true},
		{name: "three equals", value: "===", want: true},
		{name: "space", value: " ", want: false},
		{name: "letter", value: "a", want: false},
		{name: "trailing equals", value: "a=", want: false},
		{name: "leading equals", value: "=a", want: false},
		{name: "letter x", value: "x", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Blank(tt.value); got != tt.want {
				t.Errorf("Blank(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestLooksBase64(t *testing.T) {
	tests := []struct {
		name    string
		nameIn  string
		valueIn string
		want    bool
	}{
		{name: "KEY= decodes", nameIn: "KEY", valueIn: "", want: true},
		{name: "PORT= does not decode", nameIn: "PORT", valueIn: "", want: false},
		{name: "long name decodes", nameIn: "APIKEYPRODUCTIONABC", valueIn: "", want: true},
		{name: "secret-looking name decodes", nameIn: "c2VjcmV0LWJhc2U2NC1ib2R5PT0", valueIn: "", want: true},
		{name: "value not blank", nameIn: "c2VjcmV0LWJhc2U2NC1ib2R5PT0", valueIn: "x", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := LooksBase64(tt.nameIn, tt.valueIn); got != tt.want {
				t.Errorf("LooksBase64(%q, %q) = %v, want %v", tt.nameIn, tt.valueIn, got, tt.want)
			}
		})
	}
}

func TestLooksBase64URLSafe(t *testing.T) {
	// 0xfb 0xff repeated produces 6-bit groups 62 and 63, which encode as
	// '-' and '_' in the URL-safe alphabet.
	raw := make([]byte, 20)
	for i := range raw {
		if i%2 == 0 {
			raw[i] = 0xfb
		} else {
			raw[i] = 0xff
		}
	}
	enc := base64.URLEncoding.EncodeToString(raw)
	idx := strings.IndexByte(enc, '=')
	if idx < 0 {
		t.Fatalf("encoding %q has no padding; test premise broken", enc)
	}
	name, rest := enc[:idx], enc[idx+1:]
	if !strings.ContainsAny(name, "-_") {
		t.Fatalf("name %q has no '-' or '_'; test premise broken", name)
	}
	if _, err := base64.StdEncoding.DecodeString(enc); err == nil {
		t.Fatalf("StdEncoding decodes %q; test premise broken", enc)
	}

	if !LooksBase64(name, rest) {
		t.Errorf("LooksBase64(%q, %q) = false, want true (URL-safe token)", name, rest)
	}

	stdName := strings.NewReplacer("-", "+", "_", "/").Replace(name)
	if !LooksBase64(stdName, rest) {
		t.Errorf("LooksBase64(%q, %q) = false, want true (StdEncoding token)", stdName, rest)
	}
}

func TestReportName(t *testing.T) {
	tests := []struct {
		name    string
		nameIn  string
		valueIn string
		want    string
	}{
		{
			name:    "base64 secret name is shortened",
			nameIn:  "c2VjcmV0LWJhc2U2NC1ib2R5PT0",
			valueIn: "",
			want:    "c2Vj… (27 characters, looks like base64)",
		},
		{
			name:    "ordinary name unchanged",
			nameIn:  "LOG_FILE",
			valueIn: "",
			want:    "LOG_FILE",
		},
		{
			name:    "short decodable name shows all of it",
			nameIn:  "KEY",
			valueIn: "",
			want:    "KEY… (3 characters, looks like base64)",
		},
		{
			name:    "non-blank value is never shortened",
			nameIn:  "KEY",
			valueIn: "x",
			want:    "KEY",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReportName(tt.nameIn, tt.valueIn); got != tt.want {
				t.Errorf("ReportName(%q, %q) = %q, want %q", tt.nameIn, tt.valueIn, got, tt.want)
			}
		})
	}
}

func TestReportNameHidesTail(t *testing.T) {
	name := "c2VjcmV0LWJhc2U2NC1ib2R5PT0"
	out := ReportName(name, "")
	if !LooksBase64(name, "") {
		t.Fatalf("premise: LooksBase64(%q, \"\") should be true", name)
	}
	if strings.Contains(out, name[4:]) {
		t.Errorf("ReportName output %q contains name tail %q", out, name[4:])
	}
	if !strings.HasPrefix(out, name[:4]) {
		t.Errorf("ReportName output %q does not start with %q", out, name[:4])
	}
}

func TestMergeFoldCase(t *testing.T) {
	environ := []string{"Path=C:\\Windows", "windir=C:\\Windows", "=C:=C:\\work", "=D:=D:\\data", "datum_session=s"}
	vars := map[string]string{"PATH": "C:\\app", "NEW": "1"}

	got := Merge(environ, vars, true)
	want := []string{"=C:=C:\\work", "=D:=D:\\data", "NEW=1", "PATH=C:\\app", "windir=C:\\Windows"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Merge fold = %q, want %q", got, want)
	}

	// Without folding, Path and PATH are different names, as on Unix.
	got = Merge(environ, vars, false)
	want = []string{"=C:=C:\\work", "=D:=D:\\data", "NEW=1", "PATH=C:\\app", "Path=C:\\Windows", "windir=C:\\Windows"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Merge no fold = %q, want %q", got, want)
	}
}

func TestReservedIgnoresCase(t *testing.T) {
	for _, k := range []string{"DATUM_X", "datum_session", "Datum_Api_Host"} {
		if err := ValidKey(k); err == nil || !strings.Contains(err.Error(), "reserved") {
			t.Errorf("ValidKey(%q) = %v, want reserved", k, err)
		}
	}
	got := Scrub([]string{"datum_session=s", "Datum_X=1", "DATUMX=keep", "A=1"})
	if want := []string{"DATUMX=keep", "A=1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Scrub = %q, want %q", got, want)
	}
}
