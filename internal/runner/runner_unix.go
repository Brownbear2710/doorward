//go:build !windows

package runner

import "os/exec"

// prepareBackground is a no-op on platforms that do not pop up a console window.
func prepareBackground(cmd *exec.Cmd) {}
