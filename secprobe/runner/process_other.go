//go:build !unix

package runner

import (
	"os"
	"os/exec"
)

func configureProcess(_ *exec.Cmd) {}

func terminateCommand(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Signal(os.Interrupt)
	}
}

func killCommand(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
