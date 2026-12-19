package uilink

import (
	"io"
	"os"
)

type stdioConn struct {
	r io.ReadCloser
	w io.WriteCloser
}

func (s *stdioConn) Read(p []byte) (int, error)  { return s.r.Read(p) }
func (s *stdioConn) Write(p []byte) (int, error) { return s.w.Write(p) }
func (s *stdioConn) Close() error {
	err1 := s.r.Close()
	err2 := s.w.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

// OpenStdio returns a full-duplex UILink transport over the process's stdin
// (read) and stdout (write). Used on Windows (where AF_UNIX socketpair fd
// inheritance is unavailable) and anywhere a parent spawns chromiumgo-engine
// with piped stdio. Closing stdin delivers EOF to the engine for clean shutdown.
func OpenStdio() io.ReadWriteCloser {
	return &stdioConn{r: os.Stdin, w: os.Stdout}
}

// WrapPipes combines an independent reader and writer into a single
// io.ReadWriteCloser (e.g. a child process's stdout and stdin pipes).
func WrapPipes(r io.ReadCloser, w io.WriteCloser) io.ReadWriteCloser {
	return &stdioConn{r: r, w: w}
}
