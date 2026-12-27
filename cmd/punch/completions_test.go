package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/ttytest"
)

// These tests press Tab in real shells, which are set up as the README describes.

const prompt = "ready> "

// testedShell is how to start a shell that shows prompt.
type testedShell struct {
	name    string
	startup string // its startup file, in the home directory
	before  string // what the startup file has before the lines from the README
	after   string // and after them
	flags   []string
}

// Each has a handler for commands that are not found, as some systems do. It says so on
// stdout, where the scripts read the candidates.
var testedShells = []testedShell{
	{name: "bash", startup: ".bashrc", after: "PS1='" + prompt + "'\ncommand_not_found_handle() { echo unknown; }\n", flags: []string{"--noprofile", "-i"}},
	{name: "zsh", startup: ".zshrc", after: "PS1='" + prompt + "'\ncommand_not_found_handler() { echo unknown; }\n", flags: []string{"-i"}},
	{name: "fish", startup: ".config/fish/config.fish", after: "set -g fish_greeting\nfunction fish_command_not_found; echo unknown; end\nfunction fish_prompt; printf '" + prompt + "'; end\n", flags: []string{"-i"}},
}

// need skips the test if this machine lacks what it needs, unless it is for CI.
func need(t *testing.T, isThere bool, what string) {
	t.Helper()
	if isThere {
		return
	}
	if os.Getenv("CI") != "" {
		t.Fatalf("this needs %s", what)
	}
	t.Skipf("this needs %s", what)
}

// find returns the path of the shell's program. For bash, it also has the startup file
// load bash-completion, as systems do. BASH_COMPLETION names its script if that is
// elsewhere than usual.
func (shell *testedShell) find(t *testing.T) string {
	t.Helper()
	program, err := exec.LookPath(shell.name)
	need(t, err == nil, shell.name)
	if shell.name != "bash" {
		return program
	}
	err = exec.Command(program, "-c", "((BASH_VERSINFO[0] * 100 + BASH_VERSINFO[1] >= 402))").Run()
	need(t, err == nil, "bash 4.2 or later")
	scripts := []string{
		os.Getenv("BASH_COMPLETION"),
		"/usr/share/bash-completion/bash_completion",
		"/opt/homebrew/share/bash-completion/bash_completion",
	}
	i := slices.IndexFunc(scripts, func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	})
	need(t, i >= 0, "bash-completion 2")
	shell.before = ". '" + scripts[i] + "'\n"
	return program
}

// readmeSetup returns the lines that the README has a user of the shell add to their
// startup file.
func readmeSetup(t *testing.T, shell string) string {
	t.Helper()
	text, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	block := func(intro string) string {
		_, rest, ok := strings.Cut(string(text), intro)
		_, rest, hasStart := strings.Cut(rest, "\n```")
		_, rest, _ = strings.Cut(rest, "\n") // the language
		lines, _, hasEnd := strings.Cut(rest, "```")
		if !ok || !hasStart || !hasEnd {
			t.Fatalf("the README has no lines after %q", intro)
		}
		return lines
	}
	setup := block("\n" + shell + ", in `~/")
	if path := block("\nAdd this line to your shell's startup file"); shell != "fish" {
		setup = path + setup
	}
	return setup
}

// openShell starts the shell in a terminal, in a directory with a file "zebra".
func (m *cleanMachine) openShell(shell testedShell) *ttytest.Terminal {
	m.t.Helper()
	program := shell.find(m.t)
	startup := filepath.Join(m.home, shell.startup)
	if err := os.MkdirAll(filepath.Dir(startup), 0o755); err != nil {
		m.t.Fatal(err)
	}
	text := shell.before + readmeSetup(m.t, shell.name) + shell.after
	if err := os.WriteFile(startup, []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
	// A punch that the developer has installed must not stand in for the one under test.
	path := strings.Join(slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, "punch"))
		return err == nil
	}), ":")
	if shell.name == "fish" { // the README's line for PATH is not for its startup file
		path = filepath.Dir(m.punch()) + ":" + path
	}
	terminal := ttytest.Open(m.t, 100, 24)
	run := exec.Command(program, shell.flags...)
	run.Dir = m.t.TempDir()
	if err := os.WriteFile(filepath.Join(run.Dir, "zebra"), nil, 0o644); err != nil {
		m.t.Fatal(err)
	}
	run.Env = []string{"HOME=" + m.home, "PATH=" + path, "TERM=xterm-256color", "LANG=en_US.UTF-8"}
	run.Stdin, run.Stdout, run.Stderr = terminal.Program, terminal.Program, terminal.Program
	run.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := run.Start(); err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() {
		syscall.Kill(-run.Process.Pid, syscall.SIGKILL)
		run.Wait()
	})
	terminal.WaitForText(strings.TrimSpace(prompt)) // the screen has no trailing spaces
	return terminal
}

// installWithCompletions installs punch from a Recipe that generates its completions.
func (m *cleanMachine) installWithCompletions() {
	m.t.Helper()
	text, err := os.ReadFile("../../catalogue/punch.toml")
	if err != nil {
		m.t.Fatal(err)
	}
	const generate = "[generate-completions]\npunch = [\"completions\", \"{shell}\"]\n"
	m.recipes["punch"] = string(text)
	if !strings.Contains(string(text), generate) { // it has not until a release can do it
		m.recipes["punch"] += "\n" + generate
	}
	program := m.program("1.0.0")
	content, err := os.ReadFile(program)
	if err != nil {
		m.t.Fatal(err)
	}
	m.release(punchRelease("1.0.0", string(content)))
	if out := m.mustRun(program, "install", "punch"); strings.Contains(out, "Warning") {
		m.t.Errorf("installing punch said %q", out)
	}
}

func TestShellsCompletePunch(t *testing.T) {
	m := newCleanMachine(t)
	m.installWithCompletions()
	for _, shell := range testedShells {
		t.Run(shell.name, func(t *testing.T) {
			m := *m
			m.t = t
			terminal := m.openShell(shell)
			// Each line shows that Tab completed it by what is typed next.
			expect := func(typed, next, want string) {
				t.Helper()
				terminal.Press(typed + "\t")
				terminal.Press(next)
				terminal.WaitForText(prompt + want)
				terminal.Press("\x15") // Ctrl-U
				terminal.WaitForNoText(want)
			}
			expect("punch upg", "p\t.", "punch upgrade punch .")
			expect("punch install pu", ".", "punch install punch .")
			expect("punch upgrade --ref", ".", "punch upgrade --refresh .")
			expect("punch completions f", ".", "punch completions fish .")
			expect("punch search ze", ".", "punch search ze.") // not the file
			expect("punch install punch@", ".", "punch install punch@.")

			terminal.Press("punch in\t\t")
			terminal.WaitForText("info")
			terminal.WaitForText("install")
			if shell.name != "bash" {
				terminal.WaitForText("Show what is known of a Package")
			}
		})
	}
}

func TestShellsCompleteSilentlyWithNoCatalogueOrPunch(t *testing.T) {
	m := newCleanMachine(t)
	m.installWithCompletions()
	if err := os.Remove(filepath.Join(m.home, ".punch", "shared-catalogue.json")); err != nil {
		t.Fatal(err)
	}
	for _, shell := range testedShells {
		t.Run(shell.name, func(t *testing.T) {
			m := *m
			m.t = t
			terminal := m.openShell(shell)
			start := strings.TrimSpace(terminal.Text()) // some systems greet the user first
			terminal.Press("punch install \t.")
			terminal.WaitForText(prompt + "punch install .")
			// The completions are loaded by now, and do not need punch to stay silent.
			hidden := m.punch() + ".hidden"
			if err := os.Rename(m.punch(), hidden); err != nil {
				t.Fatal(err)
			}
			defer os.Rename(hidden, m.punch())
			terminal.Press("\x15punch upgrade \t.")
			terminal.WaitForText(prompt + "punch upgrade .")
			if strings.TrimSpace(terminal.Text()) != start+" punch upgrade ." {
				t.Errorf("the terminal shows more than the command line:\n%s", terminal.Text())
			}
		})
	}
}

// All shells that a Recipe can name are tested.
func TestEveryShellIsTested(t *testing.T) {
	for _, shell := range recipe.Shells {
		if !slices.ContainsFunc(testedShells, func(tested testedShell) bool { return tested.name == string(shell) }) {
			t.Errorf("%s is not tested", shell)
		}
	}
}
