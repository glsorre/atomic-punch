package cli_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/recipe"
)

// completes returns what is offered for the last of words, which follow "punch" on the
// command line, by candidate. Each has its description, or "".
func (m *machine) completes(words ...string) map[string]string {
	m.t.Helper()
	r := m.mustPunch(append([]string{"__complete"}, words...)...)
	if r.stderr != "" {
		m.t.Errorf("completing %q said %q", words, r.stderr)
	}
	offered := map[string]string{}
	for line := range strings.Lines(r.stdout) {
		candidate, description, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		offered[candidate] = description
	}
	return offered
}

// expectCompletes checks what is offered for the last of words. want has the
// candidates in alphabetical order, with a space between them.
func (m *machine) expectCompletes(words []string, want string) {
	m.t.Helper()
	var got []string
	for candidate := range m.completes(words...) {
		got = append(got, candidate)
	}
	slices.Sort(got)
	if strings.Join(got, " ") != want {
		m.t.Errorf("completing %q offers %v, want %s", words, got, want)
	}
}

func TestEveryCommandInTheHelpIsCompletedWithADescription(t *testing.T) {
	m := newMachine(t)
	want := []string{"help"}
	for _, line := range regexp.MustCompile(`(?m)^  punch ([a-z]+)`).FindAllStringSubmatch(m.mustPunch("help").stdout, -1) {
		want = append(want, line[1])
	}
	slices.Sort(want)
	m.expectCompletes([]string{""}, strings.Join(want, " "))
	for command, description := range m.completes("") {
		if description == "" {
			t.Errorf("%s has no description", command)
		}
	}
}

func TestFlagsAreCompletedForTheCommandsThatTakeThem(t *testing.T) {
	m := newMachine(t)
	for line, want := range map[string]string{
		"-":                       "--help --version",
		"install -":               "--refresh",
		"sync --p":                "--prune --refresh", // the shell picks those that match
		"sync --prune -":          "--refresh",
		"search json -":           "--json --refresh",
		"outdated --json -":       "--refresh",
		"list -":                  "--json",
		"remove -":                "",
		"nosuch -":                "",
		"--version -":             "",
		"sync ":                   "",
		"list ":                   "",
		"search ":                 "",
		"help ":                   "",
		"completions ":            "bash fish zsh",
		"completions zsh ":        "",
		"install --refresh demo ": "",
	} {
		m.expectCompletes(strings.Split(line, " "), want)
	}
	m.expectCompletes(nil, "")
}

func TestCompletionsArePrintedForEachShell(t *testing.T) {
	m := newMachine(t)
	for shell, want := range map[string]string{
		"bash": "complete -F ",
		"zsh":  "#compdef punch\n",
		"fish": "complete -c punch ",
	} {
		if r := m.mustPunch("completions", shell); !strings.Contains(r.stdout, want) {
			t.Errorf("printed %q for %s, want a mention of %q", r.stdout, shell, want)
		}
	}
	m.expectFailure([]string{"completions", "tcsh"}, `"tcsh"`, "bash, zsh, fish")
	m.expectFailure([]string{"completions"}, "Usage:")
}

func TestInstalledPackagesAreCompletedForTheCommandsThatChangeThem(t *testing.T) {
	m := newDescribedMachine(t)
	m.mustPunch("install", "demo")
	m.mustPunch("install", "jsonnet@1.0.0")
	m.expectCompletes([]string{"remove", ""}, "demo jsonnet")
	m.expectCompletes([]string{"upgrade", "de"}, "demo jsonnet")
	m.expectCompletes([]string{"upgrade", "--refresh", ""}, "demo jsonnet")
	m.expectCompletes([]string{"remove", "demo", ""}, "")
	m.expectCompletes([]string{"rollback", ""}, "")
	if got := m.completes("remove", "")["demo"]; got != "Query and transform JSON" {
		t.Errorf("demo is described as %q", got)
	}

	m.release(withOther(demoRelease("2.0.0"), "other 2.0.0"), withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.mustPunch("upgrade", "--refresh")
	m.expectCompletes([]string{"rollback", ""}, "demo") // jsonnet has no other version
}

func TestPackagesThatCanBeInstalledAreCompleted(t *testing.T) {
	m := newDescribedMachine(t)
	m.addPersonal("mine", otherRecipe)
	m.addPersonal("invalid", "nonsense")
	m.addPersonal("demo", otherRecipe) // an Override
	m.addPersonal("toonew", "minimum-punch = \"9.0.0\"\n"+otherRecipe)
	m.addPersonal("nobuild", strings.ReplaceAll(otherRecipe, "macos-arm64", "linux-arm64"))
	m.app.Version = "0.4.0"
	m.mustPunch("install", "jsonnet")
	m.expectCompletes([]string{"install", ""}, "compiler demo jsonnet mine sandbox")
	m.expectCompletes([]string{"install", "--refresh", ""}, "compiler demo jsonnet mine sandbox")
	m.expectCompletes([]string{"install", "demo@"}, "")
	m.expectCompletes([]string{"install", "demo", "@", "1"}, "") // as bash splits it
	m.expectCompletes([]string{"info", ""}, "compiler demo invalid jsonnet mine nobuild sandbox toonew")
	if got := m.completes("install", ""); got["mine"] != "" || got["sandbox"] != "Run untrusted code" {
		t.Errorf("the descriptions are %q", got)
	}
}

func TestPackageThatNoReleaseHasABuildOfIsNotCompleted(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("search", "demo")
	m.expectCompletes([]string{"install", ""}, "demo")
	m.app.Platform = recipe.LinuxX8664 // the Recipe has it, but the release does not
	m.expectCompletes([]string{"install", ""}, "")
	m.expectCompletes([]string{"info", ""}, "demo")
}

func TestInstalledPackageThatLeftTheCatalogueIsStillCompleted(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "other")
	if err := os.Remove(filepath.Join(m.personal, "other.toml")); err != nil {
		t.Fatal(err)
	}
	m.expectCompletes([]string{"install", ""}, "demo")
	m.expectCompletes([]string{"info", ""}, "demo other")
}

func TestCompletingOnlyReadsLocalFiles(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("1.0.0"))
	url, _ := m.gitRepo()
	m.register(url)
	m.mustPunch("install", "demo")
	m.now = m.now.Add(1000 * time.Hour) // so that both Catalogues are due
	asked, upstreamAsked := m.requests.Load(), m.github.Requests()
	before := snapshot(t, m.app.Home)
	tools := t.TempDir()
	gitRan := filepath.Join(tools, "git-ran")
	writeFile(t, filepath.Join(tools, "git"), "#!/bin/sh\n: >'"+gitRan+"'\nexit 1\n")
	if err := os.Chmod(filepath.Join(tools, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools)
	for _, command := range []string{"install", "info", "upgrade", "remove"} {
		if _, ok := m.completes(command, "")["demo"]; !ok {
			t.Errorf("%s does not offer demo", command)
		}
	}
	if m.requests.Load() != asked || m.github.Requests() != upstreamAsked {
		t.Error("completing used the network")
	}
	if _, err := os.Stat(gitRan); !os.IsNotExist(err) {
		t.Errorf("completing ran git (err %v)", err)
	}
	if after := snapshot(t, m.app.Home); after != before {
		t.Errorf("completing changed the files from\n%s\nto\n%s", before, after)
	}
}

// snapshot lists everything in dir with its size and when it was last changed.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var list strings.Builder
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		fmt.Fprintln(&list, path, info.Size(), info.ModTime())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return list.String()
}

func TestCompletingIsSilentWhateverIsMissing(t *testing.T) {
	for name, tt := range map[string]struct {
		prepare func(m *personalMachine)
		install string // what it offers
	}{
		"everything, before the first install": {func(m *personalMachine) {
			if err := os.RemoveAll(m.app.Home); err != nil {
				t.Fatal(err)
			}
		}, ""},
		"the Shared Catalogue": {func(m *personalMachine) {
			m.addPersonal("mine", otherRecipe)
		}, "mine"},
		"a readable Shared Catalogue": {func(m *personalMachine) {
			writeFile(t, filepath.Join(m.app.Home, "shared-catalogue.json"), "{")
			m.addPersonal("mine", otherRecipe)
		}, "mine"},
		"the Personal Catalogue": {func(m *personalMachine) {
			m.mustPunch("search", "demo")
			m.register(filepath.Join(m.personal, "missing"))
		}, "demo"},
		"a valid Wanted List": {func(m *personalMachine) {
			m.mustPunch("search", "demo")
			writeFile(t, m.wantedList(), "nonsense")
		}, "demo"},
		"the Catalogue directory": {func(m *personalMachine) {
			m.app.Catalogue = filepath.Join(m.personal, "missing")
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			m := newPersonalMachine(t, demoRelease("1.0.0"))
			tt.prepare(m)
			m.expectCompletes([]string{"install", ""}, tt.install)
			for _, command := range []string{"remove", "upgrade", "rollback"} {
				m.expectCompletes([]string{command, ""}, "")
			}
			m.completes("info", "")
		})
	}
}

func TestPackagesInACatalogueDirectoryAreCompleted(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("invalid", "nonsense")
	m.expectCompletes([]string{"install", ""}, "demo")
}
