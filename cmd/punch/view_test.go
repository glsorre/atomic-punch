package main_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/githubtest"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/ttytest"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

// runInTerminal is how a shell runs a program in the foreground. The shell
// outlives it and records the terminal's settings before and after.
const runInTerminal = `trap : INT TERM
stty -g >"$HOME/before"
"$0"
echo "exited with $?"
stty -g >"$HOME/after"`

// session is a terminal in which a shell runs the punch program.
type session struct {
	*ttytest.Terminal
	m      *cleanMachine
	shell  *exec.Cmd
	exited chan struct{}
}

// openView runs the program with no arguments, on a terminal of its own.
func (m *cleanMachine) openView(program string, env ...string) *session {
	m.t.Helper()
	s := &session{
		Terminal: ttytest.Open(m.t, 100, 24),
		m:        m,
		shell:    exec.Command("sh", "-c", runInTerminal, program),
		exited:   make(chan struct{}),
	}
	s.shell.Env = append([]string{"HOME=" + m.home, "PATH=" + os.Getenv("PATH"), "TERM=xterm-256color"}, env...)
	s.shell.Stdin, s.shell.Stdout, s.shell.Stderr = s.Program, s.Program, s.Program
	s.shell.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := s.shell.Start(); err != nil {
		m.t.Fatal(err)
	}
	go func() {
		defer close(s.exited)
		s.shell.Wait()
	}()
	m.t.Cleanup(func() {
		s.signal(syscall.SIGKILL)
		<-s.exited
	})
	return s
}

// signal sends a signal to all that runs in the terminal's foreground.
func (s *session) signal(signal syscall.Signal) { syscall.Kill(-s.shell.Process.Pid, signal) }

// waitForExit waits until punch has exited, and checks that the terminal is as
// it was before.
func (s *session) waitForExit(wantCode int) {
	s.m.t.Helper()
	s.WaitForText(fmt.Sprintf("exited with %d", wantCode))
	s.WaitForNormalScreen()
	select {
	case <-s.exited:
	case <-time.After(10 * time.Second):
		s.m.t.Fatal("the shell does not exit")
	}
	var settings [2]string
	for i, name := range []string{"before", "after"} {
		text, err := os.ReadFile(filepath.Join(s.m.home, name))
		if err != nil || len(text) == 0 {
			s.m.t.Fatalf("no settings of the terminal %s punch ran (err %v)", name, err)
		}
		settings[i] = string(text)
	}
	if settings[0] != settings[1] {
		s.m.t.Errorf("the terminal's settings are\n%s, want\n%s", settings[1], settings[0])
	}
}

func TestPunchWithNoArgumentsRestoresTheTerminal(t *testing.T) {
	m := newCleanMachine(t)
	program := m.program("1.0.0")
	m.release(punchRelease("1.0.0", "#!/bin/sh\n"))
	for name, test := range map[string]struct {
		stop     func(*session)
		wantCode int
	}{
		"q":         {func(s *session) { s.Press("q") }, 0},
		"Ctrl-C":    {func(s *session) { s.Press("\x03") }, 0},
		"interrupt": {func(s *session) { s.signal(syscall.SIGINT) }, 1},
		"terminate": {func(s *session) { s.signal(syscall.SIGTERM) }, 1},
	} {
		t.Run(name, func(t *testing.T) {
			m := *m
			m.t = t
			s := m.openView(program)
			s.WaitForText("Nothing is installed")
			if !s.IsFullScreen() {
				t.Error("the view does not use the full screen")
			}
			test.stop(s)
			s.waitForExit(test.wantCode)
		})
	}
}

func TestPunchWithNoArgumentsNeedsATerminal(t *testing.T) {
	m := newCleanMachine(t)
	program := m.program("1.0.0")
	out, err := m.run(program) // neither input nor output is a terminal
	if err == nil || !strings.HasPrefix(out, "Usage:") {
		t.Errorf("printed %q (err %v), want the usage", out, err)
	}
	cmd := exec.Command(program) // only the input is one
	cmd.Stdin = ttytest.Open(t, 100, 24).Program
	text, err := cmd.CombinedOutput()
	if err == nil || !strings.HasPrefix(string(text), "Usage:") {
		t.Errorf("printed %q (err %v), want the usage", text, err)
	}
}

func TestViewKeepsSSHOffTheTerminal(t *testing.T) {
	m := newCleanMachine(t)
	program := m.program("1.0.0")
	m.release(punchRelease("1.0.0", "#!/bin/sh\n"))
	if err := os.MkdirAll(filepath.Join(m.home, ".punch"), 0o755); err != nil {
		t.Fatal(err)
	}
	settings := "[catalogues]\npersonal = \"git@example.invalid:recipes\"\n"
	if err := os.WriteFile(filepath.Join(m.home, ".punch", "punch.toml"), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	m.tool("fake-ssh", `echo "Enter passphrase" >/dev/tty; echo "ssh was run" >&2; exit 1`)
	s := m.openView(program, "GIT_SSH_COMMAND="+filepath.Join(m.tools, "fake-ssh"))
	s.WaitForText("ssh was run") // in the warning
	if strings.Contains(s.Text(), "Enter passphrase") {
		t.Errorf("ssh wrote to the terminal:\n%s", s.Text())
	}
	s.Press("q")
	s.waitForExit(0)
}

func TestViewKeepsAPackagesOwnCommandOffTheTerminal(t *testing.T) {
	m := newCleanMachine(t)
	program := m.program("1.0.0")
	name := "noisy-" + string(recipe.CurrentPlatform())
	m.github.SetReleases(githubtest.Release{Repo: "acme/noisy", Tag: "v1.0.0", Files: []githubtest.File{{
		Name:    name,
		Content: "#!/bin/sh\n(: >/dev/tty) 2>/dev/null && touch \"$HOME/had-terminal\"\necho completions\n",
	}}})
	recipes := t.TempDir()
	text := fmt.Sprintf("[github]\nrepo = \"acme/noisy\"\ntag = \"v{version}\"\n[files]\n%s = %q\n[generate-completions]\nnoisy = [\"{shell}\"]\n",
		recipe.CurrentPlatform(), name)
	if err := os.WriteFile(filepath.Join(recipes, "noisy.toml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := catalogue.Publish(t.Context(), upstream.Client{GitHubURL: m.github.URL}, recipes, m.published); err != nil {
		t.Fatal(err)
	}
	s := m.openView(program)
	s.Press("/noisy")
	s.WaitForText("> noisy")
	s.Press("\ri")
	s.WaitForText("Installed noisy 1.0.0")
	if _, err := os.Stat(filepath.Join(m.home, "had-terminal")); !os.IsNotExist(err) {
		t.Errorf("the Package's command could use the terminal (err %v)", err)
	}
	s.Press("q")
	s.waitForExit(0)
	if _, err := os.Stat(filepath.Join(m.home, ".punch", "share", "zsh", "site-functions", "_noisy")); err != nil {
		t.Errorf("the completions are missing: %v", err)
	}
}
