//go:build linux

package shell

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

var errInterrupt = errors.New("shell: interrupted")

func terminalFile(reader io.Reader) (*os.File, bool) {
	file, ok := reader.(*os.File)
	if !ok {
		return nil, false
	}
	var state syscall.Termios
	_, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, file.Fd(), uintptr(syscall.TCGETS),
		uintptr(unsafe.Pointer(&state)), 0, 0, 0)
	if errno != 0 {
		return nil, false
	}
	return file, true
}

func makeRaw(fd uintptr) (syscall.Termios, error) {
	var original syscall.Termios
	if _, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, fd, uintptr(syscall.TCGETS),
		uintptr(unsafe.Pointer(&original)), 0, 0, 0); errno != 0 {
		return original, errno
	}
	raw := original
	raw.Iflag &^= syscall.BRKINT | syscall.ICRNL | syscall.INPCK | syscall.ISTRIP | syscall.IXON
	raw.Oflag &^= syscall.OPOST
	raw.Lflag &^= syscall.ECHO | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0
	if _, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, fd, uintptr(syscall.TCSETS),
		uintptr(unsafe.Pointer(&raw)), 0, 0, 0); errno != 0 {
		return original, errno
	}
	return original, nil
}

func restoreTerminal(fd uintptr, state syscall.Termios) {
	_, _, _ = syscall.Syscall6(syscall.SYS_IOCTL, fd, uintptr(syscall.TCSETS),
		uintptr(unsafe.Pointer(&state)), 0, 0, 0)
}

func (s *Shell) loopTerminal(file *os.File, banner string) error {
	if banner != "" {
		fmt.Fprintln(s.out, banner)
	}
	original, err := makeRaw(file.Fd())
	if err != nil {
		return err
	}
	defer restoreTerminal(file.Fd(), original)
	reader := bufio.NewReader(file)
	for {
		line, err := s.readLineTerminal(reader, ">>> ")
		if errors.Is(err, errInterrupt) {
			fmt.Fprintln(s.out)
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Fprintln(s.out)
				return nil
			}
			return err
		}
		line = strings.TrimSpace(line)
		switch line {
		case "exit", "quit":
			return nil
		case "history":
			for _, entry := range s.historyEntries() {
				fmt.Fprintln(s.out, entry)
			}
			continue
		}
		_ = s.Run(line)
	}
}

func (s *Shell) readLineTerminal(reader *bufio.Reader, prompt string) (string, error) {
	editor := &lineEditor{}
	editor.setHistory(s.historyEntries())
	redraw := func() {
		fmt.Fprintf(s.out, "\r\x1b[2K%s%s", prompt, editor.line())
		if back := len(editor.buffer) - editor.cursor; back > 0 {
			fmt.Fprintf(s.out, "\r\x1b[%dC", len(prompt)+editor.cursor)
		}
	}
	redraw()
	for {
		byteValue, err := reader.ReadByte()
		if err != nil {
			return "", err
		}
		switch {
		case byteValue == '\r' || byteValue == '\n':
			fmt.Fprint(s.out, "\r\n")
			return editor.line(), nil
		case byteValue == 127 || byteValue == 8:
			editor.backspace()
			redraw()
		case byteValue == 4: // Ctrl-D
			if len(editor.buffer) == 0 {
				return "", io.EOF
			}
			editor.delete()
			redraw()
		case byteValue == 3: // Ctrl-C
			return "", errInterrupt
		case byteValue == 1: // Ctrl-A
			editor.home()
			redraw()
		case byteValue == 5: // Ctrl-E
			editor.end()
			redraw()
		case byteValue == 11: // Ctrl-K
			editor.killAfter()
			redraw()
		case byteValue == 21: // Ctrl-U
			editor.killBefore()
			redraw()
		case byteValue == 23: // Ctrl-W
			editor.deleteWord()
			redraw()
		case byteValue == 12: // Ctrl-L
			fmt.Fprint(s.out, "\x1b[H\x1b[2J")
			redraw()
		case byteValue == 9: // Tab
			s.completeLine(editor, prompt)
			redraw()
		case byteValue == 0x1b:
			if err := readEscape(reader, editor); err != nil {
				return "", err
			}
			redraw()
		case byteValue < 0x20:
			// Ignore other control bytes.
		default:
			if err := reader.UnreadByte(); err != nil {
				return "", err
			}
			r, _, err := reader.ReadRune()
			if err != nil {
				return "", err
			}
			if r == utf8.RuneError {
				continue
			}
			editor.insert(r)
			redraw()
		}
	}
}

func readEscape(reader *bufio.Reader, editor *lineEditor) error {
	next, err := reader.ReadByte()
	if err != nil {
		return err
	}
	if next != '[' {
		return nil
	}
	code, err := reader.ReadByte()
	if err != nil {
		return err
	}
	switch code {
	case 'A':
		editor.previousHistory()
	case 'B':
		editor.nextHistory()
	case 'C':
		editor.move(1)
	case 'D':
		editor.move(-1)
	case 'H':
		editor.home()
	case 'F':
		editor.end()
	case '1', '2', '3', '4':
		terminator, err := reader.ReadByte()
		if err != nil {
			return err
		}
		if terminator != '~' {
			return nil
		}
		switch code {
		case '1', '7':
			editor.home()
		case '4', '8':
			editor.end()
		case '3':
			editor.delete()
		}
	}
	return nil
}

func (s *Shell) completionCandidates() []string {
	set := make(map[string]bool)
	for name := range s.Symbols() {
		set[name] = true
	}
	for _, name := range []string{"exit", "quit", "history"} {
		set[name] = true
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (s *Shell) completeLine(editor *lineEditor, prompt string) {
	start, prefix, matches := editor.completionMatches(s.completionCandidates())
	if prefix == "" || len(matches) == 0 {
		return
	}
	if len(matches) == 1 {
		editor.applyCompletion(start, matches[0])
		return
	}
	fmt.Fprint(s.out, "\r\n")
	fmt.Fprintln(s.out, strings.Join(matches, "  "))
	fmt.Fprintf(s.out, "%s%s", prompt, editor.line())
}
