//go:build windows

package runner

import (
	"strings"
	"testing"
	"time"
)

func TestPrepareBackgroundHidesWindow(t *testing.T) {
	cmd := shellCommand("echo hi")
	prepareBackground(cmd)

	if cmd.SysProcAttr == nil {
		t.Fatal("SysProcAttr = nil, want hidden-window attributes")
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Error("HideWindow = false, want true")
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow != createNoWindow {
		t.Errorf("CreationFlags = %#x, want CREATE_NO_WINDOW (%#x) set", cmd.SysProcAttr.CreationFlags, createNoWindow)
	}
}

func TestRunWithHiddenWindowStillCapturesOutput(t *testing.T) {
	result, err := Run("echo hi", "", 5*time.Second)
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if !strings.Contains(result.Output, "hi") {
		t.Errorf("Output = %q, want it to contain %q", result.Output, "hi")
	}
	if result.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", result.ExitCode)
	}
	if result.TimedOut {
		t.Error("TimedOut = true, want false")
	}
}
