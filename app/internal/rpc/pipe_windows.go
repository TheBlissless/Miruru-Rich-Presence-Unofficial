//go:build windows

package rpc

import (
	"fmt"
	"os"
	"time"

	winio "github.com/Microsoft/go-winio"
)

// dialPipe opens Discord's local RPC named pipe discord-ipc-<index>.
//
// The pipe must be opened with overlapped I/O: a synchronous (non-
// overlapped) pipe handle cannot run a pending ReadFile and a WriteFile at
// the same time, so as soon as the read loop starts blocking, every write
// (activity updates, pings) hangs forever. winio.DialPipe opens the handle
// with FILE_FLAG_OVERLAPPED and registers it with Go's poller — concurrent
// reads/writes and real I/O deadlines both work.
func dialPipe(index int) (connIO, error) {
	path := fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, index)
	timeout := 2 * time.Second
	return winio.DialPipe(path, &timeout)
}

func pid() int { return os.Getpid() }
