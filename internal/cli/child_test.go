package cli

import (
	"os/exec"
	"testing"
)

func TestRunChildReturnsExitStatus(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not on PATH")
	}
	for want, script := range map[int]string{0: "exit 0", 7: "exit 7", 3: `[ "$APP_KEY" = v ] && exit 3`} {
		got, err := RunChild(sh, []string{"sh", "-c", script}, []string{"APP_KEY=v"})
		if err != nil {
			t.Fatalf("RunChild(%q): %v", script, err)
		}
		if got != want {
			t.Errorf("RunChild(%q) = %d, want %d", script, got, want)
		}
	}
}

func TestRunChildStartFailure(t *testing.T) {
	if _, err := RunChild("/nonexistent/program", []string{"program"}, nil); err == nil {
		t.Fatal("RunChild of a missing program returned no error")
	}
}
