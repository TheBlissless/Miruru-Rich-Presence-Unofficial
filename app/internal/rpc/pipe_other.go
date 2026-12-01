//go:build !windows

package rpc

import (
	"errors"
	"os"
)

// dialPipe is Windows-only; on other platforms the client just keeps
// retrying so the app still runs (used by tests).
func dialPipe(index int) (connIO, error) {
	return nil, errors.New("discord ipc pipes are only available on windows")
}

func pid() int { return os.Getpid() }
