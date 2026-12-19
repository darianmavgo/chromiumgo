//go:build !unix

package uilink

import (
	"errors"
	"io"
	"os"
)

const EnvFD = "CHROMIUMGO_UI_FD"

func OpenFD(int) (io.ReadWriteCloser, error) {
	return nil, errors.New("uilink: AF_UNIX fd inheritance requires a unix host")
}

func OpenEnv() (io.ReadWriteCloser, error) { return nil, nil }

func Socketpair() (parent, child *os.File, err error) {
	return nil, nil, errors.New("uilink: AF_UNIX socketpair requires a unix host")
}
