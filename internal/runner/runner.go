// Package runner executes a service's configured start/stop command.
package runner

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// maxOutputBytes caps the combined output kept for one command. Once the cap
// is reached, later output is discarded so a chatty child never blocks.
const maxOutputBytes = 32 << 10

// Result is one completed or still-running command.
type Result struct {
	Output   string
	ExitCode int
	TimedOut bool
}

// Run executes command through the OS shell in workDir, waiting up to timeout.
// A non-zero exit is a result rather than an error; only a bad configuration,
// a failure to start the shell or an unexpected wait error is returned.
func Run(command, workDir string, timeout time.Duration) (Result, error) {
	if strings.TrimSpace(command) == "" {
		return Result{}, errors.New("runner: empty command")
	}
	if workDir != "" {
		info, err := os.Stat(workDir)
		if err != nil {
			return Result{}, fmt.Errorf("runner: working directory %q: %w", workDir, err)
		}
		if !info.IsDir() {
			return Result{}, fmt.Errorf("runner: working directory %q is not a directory", workDir)
		}
	}

	cmd := shellCommand(command)
	prepareBackground(cmd)
	if workDir != "" {
		cmd.Dir = workDir
	}
	output := newCappedBuffer(maxOutputBytes)
	cmd.Stdout = output
	cmd.Stderr = output

	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("runner: start command: %w", err)
	}

	// Wait runs in its own goroutine so a timeout can return while the child
	// keeps running; the goroutine still reaps the process when it exits.
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case err := <-done:
		result := Result{Output: output.String()}
		if err != nil {
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) {
				return Result{}, fmt.Errorf("runner: wait for command: %w", err)
			}
			result.ExitCode = exitErr.ExitCode()
		}
		return result, nil
	case <-timer.C:
		return Result{Output: output.String(), TimedOut: true}, nil
	}
}

// shellCommand chooses the platform shell that can run a configured command.
func shellCommand(command string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.Command("cmd.exe", "/C", command)
	}
	return exec.Command("/bin/sh", "-c", command)
}

// cappedBuffer collects output up to a fixed limit. It is safe for concurrent
// writes from the child's output pipes and reads from a timing-out caller.
type cappedBuffer struct {
	mu    sync.Mutex
	buf   []byte
	limit int
}

// newCappedBuffer returns an empty buffer that keeps at most limit bytes.
func newCappedBuffer(limit int) *cappedBuffer {
	return &cappedBuffer{limit: limit}
}

// Write appends p until the buffer is full and reports success for all of p,
// so excess output is discarded without surfacing an error to the child.
func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.limit - len(b.buf); room > 0 {
		if len(p) > room {
			b.buf = append(b.buf, p[:room]...)
		} else {
			b.buf = append(b.buf, p...)
		}
	}
	return len(p), nil
}

// String returns a copy of the output collected so far.
func (b *cappedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}
