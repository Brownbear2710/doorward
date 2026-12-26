//go:build windows

package runner

import (
	"os/exec"
	"syscall"
)

// createNoWindow asks Windows not to allocate a console for the child.
const createNoWindow = 0x08000000

// prepareBackground hides the console window a command would otherwise pop up.
func prepareBackground(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
