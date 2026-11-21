package naming

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestValid(t *testing.T) {
	accept := []string{"web", "a", "web-x7k2qz", strings.Repeat("a", 63)}
	for _, name := range accept {
		if err := Valid(name); err != nil {
			t.Errorf("Valid(%q) = %v, want nil", name, err)
		}
	}

	reject := make([]string, 0, 7+len(Reserved))
	reject = append(reject, "", "Web", "1web", "web-", "web_x", "-web", strings.Repeat("a", 64))
	reject = append(reject, Reserved...)
	for _, name := range reject {
		if err := Valid(name); err == nil {
			t.Errorf("Valid(%q) = nil, want error", name)
		}
	}
}

func TestValidMessages(t *testing.T) {
	cases := map[string]string{
		"":                      "app name is empty",
		strings.Repeat("a", 64): `app name "` + strings.Repeat("a", 64) + `" is longer than 63 characters`,
		"Web":                   `app name "Web" must be lowercase letters, digits and '-', start with a letter and end with a letter or digit`,
		"set":                   `app name "set" is reserved`,
	}
	for name, want := range cases {
		err := Valid(name)
		if err == nil || err.Error() != want {
			t.Errorf("Valid(%q) = %v, want %q", name, err, want)
		}
	}
}

func TestSuffix(t *testing.T) {
	const alphabet = "bcdfghjklmnpqrstvwxz2456789"
	for i := 0; i < 1000; i++ {
		s := Suffix()
		if len(s) != 6 {
			t.Fatalf("Suffix() = %q, length %d, want 6", s, len(s))
		}
		for _, c := range s {
			if !strings.ContainsRune(alphabet, c) {
				t.Fatalf("Suffix() = %q contains %q outside alphabet", s, c)
			}
		}
	}
}

func TestSuggestFirstFree(t *testing.T) {
	ctx := context.Background()
	got, err := Suggest(ctx, "web", func(context.Context, string) (bool, error) { return false, nil })
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if !strings.HasPrefix(got, "web-") || len(got) != len("web-")+SuffixLen {
		t.Errorf("Suggest = %q, want web-xxxxxx", got)
	}
	if err := Valid(got); err != nil {
		t.Errorf("Suggest = %q fails Valid: %v", got, err)
	}
}

func TestSuggestFourthCandidate(t *testing.T) {
	ctx := context.Background()
	calls := 0
	var seen []string
	got, err := Suggest(ctx, "web", func(_ context.Context, name string) (bool, error) {
		calls++
		seen = append(seen, name)
		return calls <= 3, nil
	})
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if calls != 4 {
		t.Errorf("exists called %d times, want 4", calls)
	}
	if got != seen[3] {
		t.Errorf("Suggest = %q, want 4th candidate %q", got, seen[3])
	}
}

func TestSuggestAllTaken(t *testing.T) {
	ctx := context.Background()
	calls := 0
	_, err := Suggest(ctx, "web", func(context.Context, string) (bool, error) {
		calls++
		return true, nil
	})
	if err == nil {
		t.Fatal("Suggest returned nil error, want no-unused-name error")
	}
	if want := `no unused name found for "web" after 10 tries`; err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	if calls != 10 {
		t.Errorf("exists called %d times, want 10", calls)
	}
}

func TestSuggestErrorPassthrough(t *testing.T) {
	sentinel := errors.New("boom")
	_, err := Suggest(context.Background(), "web", func(context.Context, string) (bool, error) {
		return false, sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Errorf("error = %v, want sentinel", err)
	}
	if err != sentinel {
		t.Errorf("error not returned unchanged: %v", err)
	}
}

func TestSuggestLongBase(t *testing.T) {
	base := strings.Repeat("a", 63)
	got, err := Suggest(context.Background(), base, func(context.Context, string) (bool, error) { return false, nil })
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if len(got) > MaxLen {
		t.Errorf("Suggest = %q, length %d > %d", got, len(got), MaxLen)
	}
	if strings.Contains(got, "--") {
		t.Errorf("Suggest = %q contains \"--\"", got)
	}
	if err := Valid(got); err != nil {
		t.Errorf("Suggest = %q fails Valid: %v", got, err)
	}
}

func TestSuggestCutAfterDash(t *testing.T) {
	// 55 letters, then '-' at index 55: cutting to MaxLen-1-SuffixLen = 56
	// characters leaves a trailing '-' that must be trimmed.
	base := strings.Repeat("a", 55) + "-" + "bbbb"
	got, err := Suggest(context.Background(), base, func(context.Context, string) (bool, error) { return false, nil })
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if strings.Contains(got, "--") {
		t.Errorf("Suggest = %q contains \"--\"", got)
	}
	if want := strings.Repeat("a", 55) + "-"; !strings.HasPrefix(got, want) {
		t.Errorf("Suggest = %q, want prefix %q", got, want)
	}
	if err := Valid(got); err != nil {
		t.Errorf("Suggest = %q fails Valid: %v", got, err)
	}
}
