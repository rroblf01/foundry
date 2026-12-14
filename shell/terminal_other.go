//go:build !linux

package shell

import (
	"io"
	"os"
)

func terminalFile(io.Reader) (*os.File, bool) { return nil, false }

func (s *Shell) loopTerminal(*os.File, string) error { return nil }
