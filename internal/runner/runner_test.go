package runner

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRunEchoCapturesOutput(t *testing.T) {
	result, err := Run("echo hello", "", 5*time.Second)
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if !strings.Contains(result.Output, "hello") {
		t.Errorf("Output = %q, want it to contain %q", result.Output, "hello")
	}
	if result.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", result.ExitCode)
	}
	if result.TimedOut {
		t.Error("TimedOut = true, want false")
	}
}

func TestRunNonZeroExitIsResult(t *testing.T) {
	result, err := Run("exit 3", "", 5*time.Second)
	if err != nil {
		t.Fatalf("Run error = %v, want nil for non-zero exit", err)
	}
	if result.ExitCode != 3 {
		t.Errorf("ExitCode = %d, want 3", result.ExitCode)
	}
	if result.TimedOut {
		t.Error("TimedOut = true, want false")
	}
}

func TestRunUsesWorkDir(t *testing.T) {
	dir := t.TempDir()
	const marker = "doorward-runner-marker"
	if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte(marker), 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	command := "cat marker.txt"
	if runtime.GOOS == "windows" {
		command = "type marker.txt"
	}
	result, err := Run(command, dir, 5*time.Second)
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if !strings.Contains(result.Output, marker) {
		t.Errorf("Output = %q, want it to contain %q", result.Output, marker)
	}
	if result.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", result.ExitCode)
	}
}

func TestRunMissingWorkDirIsError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	result, err := Run("echo hello", missing, 5*time.Second)
	if err == nil {
		t.Fatal("Run error = nil, want an error for a missing working directory")
	}
	if result != (Result{}) {
		t.Errorf("result = %+v, want zero Result on error", result)
	}
}

func TestRunFileWorkDirIsError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-dir.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}

	if _, err := Run("echo hello", file, 5*time.Second); err == nil {
		t.Fatal("Run error = nil, want an error for a non-directory working directory")
	}
}

func TestRunEmptyCommandIsError(t *testing.T) {
	for _, command := range []string{"", "   ", "\t\n"} {
		result, err := Run(command, "", 5*time.Second)
		if err == nil {
			t.Errorf("Run(%q) error = nil, want an error", command)
			continue
		}
		if !strings.Contains(err.Error(), "empty command") {
			t.Errorf("Run(%q) error = %q, want it to mention an empty command", command, err)
		}
		if result != (Result{}) {
			t.Errorf("Run(%q) result = %+v, want zero Result", command, result)
		}
	}
}

func TestRunTimeoutReturnsPromptly(t *testing.T) {
	command := "sleep 0.5"
	limit := 400 * time.Millisecond
	if runtime.GOOS == "windows" {
		// ping needs about a second for two attempts; it exits on its own soon
		// after the test returns instead of leaving a long-lived process.
		command = "ping -n 2 127.0.0.1 > nul"
		limit = 750 * time.Millisecond
	}

	start := time.Now()
	result, err := Run(command, "", 100*time.Millisecond)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("Run error = %v, want nil on timeout", err)
	}
	if !result.TimedOut {
		t.Fatal("TimedOut = false, want true")
	}
	if elapsed > limit {
		t.Errorf("Run took %v, want it to return well before the command finishes", elapsed)
	}
}

func TestRunTimeoutKeepsPartialOutput(t *testing.T) {
	command := "echo started && sleep 0.5"
	if runtime.GOOS == "windows" {
		command = "echo started & ping -n 2 127.0.0.1 > nul"
	}

	result, err := Run(command, "", 200*time.Millisecond)
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if !result.TimedOut {
		t.Fatal("TimedOut = false, want true")
	}
	if !strings.Contains(result.Output, "started") {
		t.Errorf("Output = %q, want it to contain output written before the timeout", result.Output)
	}
}

func TestCappedBufferKeepsLimitAndDiscardsRest(t *testing.T) {
	buf := newCappedBuffer(8)

	if n, err := buf.Write([]byte("abcdefghij")); n != 10 || err != nil {
		t.Fatalf("Write = (%d, %v), want (10, nil)", n, err)
	}
	if got := buf.String(); got != "abcdefgh" {
		t.Errorf("String = %q, want %q", got, "abcdefgh")
	}

	// Output past the limit is accepted but not stored, so the child keeps
	// writing instead of blocking or failing.
	if n, err := buf.Write([]byte("klm")); n != 3 || err != nil {
		t.Fatalf("second Write = (%d, %v), want (3, nil)", n, err)
	}
	if got := buf.String(); got != "abcdefgh" {
		t.Errorf("String after overflow = %q, want %q", got, "abcdefgh")
	}
}

func TestCappedBufferConcurrentWriteAndRead(t *testing.T) {
	buf := newCappedBuffer(64)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 1000 {
			_, _ = buf.Write([]byte("chunk"))
		}
	}()
	for range 1000 {
		_ = buf.String()
	}
	wg.Wait()

	if got := buf.String(); len(got) != 64 {
		t.Errorf("len(String) = %d, want 64", len(got))
	}
}
