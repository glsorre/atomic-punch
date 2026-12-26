// Package ttytest provides a terminal whose screen tests can look at.
package ttytest

import (
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/creack/pty"
)

// timeout is how long to wait for the screen to become as expected.
const timeout = 10 * time.Second

// Terminal is a pseudo-terminal and what it shows.
type Terminal struct {
	// Program is the end for the program under test.
	Program *os.File

	t      *testing.T
	user   *os.File
	mu     sync.Mutex // guards screen, but for the replies that are read from it
	screen *cvt.Emulator
}

// Open returns a terminal that is closed when the test ends. Cleanups that the
// test registers later run before that.
func Open(t *testing.T, columns, rows int) *Terminal {
	t.Helper()
	user, program, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := pty.Setsize(program, &pty.Winsize{Cols: uint16(columns), Rows: uint16(rows)}); err != nil {
		t.Fatal(err)
	}
	terminal := &Terminal{Program: program, t: t, user: user, screen: cvt.NewEmulator(columns, rows)}
	go io.Copy(user, terminal.screen) // the replies to the program's queries
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, err := user.Read(buffer)
			terminal.mu.Lock()
			terminal.screen.Write(buffer[:n])
			terminal.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		program.Close()
		user.Close()
		terminal.screen.Close()
	})
	return terminal
}

// Press sends keys to the program, as a terminal encodes them.
func (terminal *Terminal) Press(keys string) {
	terminal.t.Helper()
	if _, err := io.WriteString(terminal.user, keys); err != nil {
		terminal.t.Fatal(err)
	}
}

// Text returns what is on the screen.
func (terminal *Terminal) Text() string {
	terminal.mu.Lock()
	defer terminal.mu.Unlock()
	return terminal.screen.String()
}

// IsFullScreen reports whether the program has switched to the alternate screen.
func (terminal *Terminal) IsFullScreen() bool {
	terminal.mu.Lock()
	defer terminal.mu.Unlock()
	return terminal.screen.IsAltScreen()
}

// IsCursorHidden reports whether the program has hidden the cursor.
func (terminal *Terminal) IsCursorHidden() bool {
	terminal.mu.Lock()
	defer terminal.mu.Unlock()
	return terminal.screen.CursorHidden()
}

// WaitFor waits until the terminal is as described.
func (terminal *Terminal) WaitFor(what string, isSo func() bool) {
	terminal.t.Helper()
	for deadline := time.Now().Add(timeout); !isSo(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			terminal.t.Fatalf("the terminal does not show %s:\n%s", what, terminal.Text())
		}
	}
}

// WaitForText waits until text is on the screen.
func (terminal *Terminal) WaitForText(text string) {
	terminal.t.Helper()
	terminal.WaitFor(text, func() bool { return strings.Contains(terminal.Text(), text) })
}

// WaitForNoText waits until text is not on the screen.
func (terminal *Terminal) WaitForNoText(text string) {
	terminal.t.Helper()
	terminal.WaitFor("the absence of "+text, func() bool { return !strings.Contains(terminal.Text(), text) })
}

// WaitForNormalScreen waits until the program has left the full screen and shows
// the cursor again.
func (terminal *Terminal) WaitForNormalScreen() {
	terminal.t.Helper()
	terminal.WaitFor("the normal screen", func() bool { return !terminal.IsFullScreen() && !terminal.IsCursorHidden() })
}
