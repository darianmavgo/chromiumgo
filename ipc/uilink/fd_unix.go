//go:build unix

package uilink

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"syscall"
)

// EnvFD is the environment variable carrying an inherited AF_UNIX socketpair fd
// (matching godeep's GODEEP_UI_FD convention).
const EnvFD = "CHROMIUMGO_UI_FD"

// OpenFD validates that fd >= 3 is an inherited AF_UNIX socket, marks it
// close-on-exec and non-blocking (pollable so Close wakes Read), and wraps it.
func OpenFD(fd int) (io.ReadWriteCloser, error) {
	if fd < 3 {
		return nil, fmt.Errorf("uilink: fd %d must be >= 3", fd)
	}
	sa, err := syscall.Getsockname(fd)
	if err != nil {
		return nil, fmt.Errorf("uilink: fd %d: %w", fd, err)
	}
	if _, ok := sa.(*syscall.SockaddrUnix); !ok {
		return nil, fmt.Errorf("uilink: fd %d is not a Unix-domain socket", fd)
	}
	syscall.CloseOnExec(fd)
	if err := syscall.SetNonblock(fd, true); err != nil {
		return nil, fmt.Errorf("uilink: fd %d nonblock: %w", fd, err)
	}
	return os.NewFile(uintptr(fd), "uilink"), nil
}

// OpenEnv opens the inherited AF_UNIX socketpair descriptor named by EnvFD,
// unsetting EnvFD so child processes never inherit it.
func OpenEnv() (io.ReadWriteCloser, error) {
	v := os.Getenv(EnvFD)
	if v == "" {
		return nil, nil
	}
	_ = os.Unsetenv(EnvFD)
	fd, err := strconv.Atoi(v)
	if err != nil {
		return nil, fmt.Errorf("uilink: %s=%q: %w", EnvFD, v, err)
	}
	return OpenFD(fd)
}

// Socketpair creates a connected AF_UNIX SOCK_STREAM pair of *os.File handles
// suitable for passing one end to a child engine process or testing in-process.
func Socketpair() (parent, child *os.File, err error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, nil, err
	}
	syscall.CloseOnExec(fds[0])
	syscall.CloseOnExec(fds[1])
	_ = syscall.SetNonblock(fds[0], true)
	_ = syscall.SetNonblock(fds[1], true)
	return os.NewFile(uintptr(fds[0]), "uilink-ui"), os.NewFile(uintptr(fds[1]), "uilink-engine"), nil
}
