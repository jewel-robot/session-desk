//go:build !windows

package sessions

import (
	"errors"
	"os/exec"
)

func configureCommand(cmd *exec.Cmd) {}

func startTerminal(ResumePlan) error { return errors.ErrUnsupported }
