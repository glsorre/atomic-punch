package cli_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// npmInstall runs the installed npm the way a user does.
func (m *machine) npmInstall(name string) {
	m.t.Helper()
	if out, err := m.onPath("npm", "install", "-g", name).CombinedOutput(); err != nil {
		m.t.Fatalf("npm install -g %s: %v: %s", name, err, out)
	}
}

// onPath prepares a command that finds others in bin, as in the user's shell.
func (m *machine) onPath(command string, args ...string) *exec.Cmd {
	c := exec.Command(m.command(command), args...)
	c.Env = append(os.Environ(), "PATH="+filepath.Join(m.app.Home, "bin")+":/usr/bin:/bin")
	return c
}

func (m *machine) expectGlobalPrints(command, want string) {
	m.t.Helper()
	out, err := m.onPath(command).Output()
	if got := strings.TrimSpace(string(out)); err != nil || got != want {
		m.t.Errorf("%s printed %q (err %v), want %q", command, got, err, want)
	}
}

func expectMentions(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("got %q, want a mention of %q", text, w)
		}
	}
}

const nativeCodeNote = "native code"

func TestNPMGlobalsSurviveUpgradeAndRollback(t *testing.T) {
	m, site := newNodeMachine(t, nodeRelease(t, "22.3.0", true))
	m.mustPunch("install", "node")
	m.npmInstall("cowsay")
	m.expectGlobalPrints("cowsay", "22.3.0 cowsay")

	site.SetReleases(nodeRelease(t, "22.4.0", true))
	if r := m.mustPunch("upgrade"); strings.Contains(r.stderr, nativeCodeNote) {
		t.Errorf("a minor upgrade said %q", r.stderr)
	}
	m.expectGlobalPrints("cowsay", "22.4.0 cowsay")

	site.SetReleases(nodeRelease(t, "24.0.0", true))
	expectMentions(t, m.mustPunch("upgrade", "node").stderr, nativeCodeNote, "npm install -g", "cowsay")
	m.expectGlobalPrints("cowsay", "24.0.0 cowsay")

	expectMentions(t, m.mustPunch("rollback", "node").stderr, nativeCodeNote)
	m.expectGlobalPrints("cowsay", "22.4.0 cowsay")

	expectMentions(t, m.mustPunch("install", "node@24").stderr, nativeCodeNote)
	m.expectGlobalPrints("cowsay", "24.0.0 cowsay")
}

func TestMajorUpgradeWithoutNPMGlobalsSaysNothingOfThem(t *testing.T) {
	m, site := newNodeMachine(t, nodeRelease(t, "22.3.0", true))
	m.mustPunch("install", "node")
	site.SetReleases(nodeRelease(t, "24.0.0", true))
	if r := m.mustPunch("upgrade"); strings.Contains(r.stderr, nativeCodeNote) {
		t.Errorf("said %q", r.stderr)
	}
}

func TestSettingUpNPMLeavesThePackageIntact(t *testing.T) {
	m, _ := newNodeMachine(t, nodeRelease(t, "22.3.0", true))
	m.mustPunch("install", "node")
	m.npmInstall("cowsay")
	if r := m.mustPunch("install", "node"); strings.Contains(r.stderr, "Downloading") {
		t.Errorf("Node was not intact: %q", r.stderr)
	}
	entries, err := os.ReadDir(filepath.Dir(m.app.Home))
	if err != nil || len(entries) != 1 {
		t.Errorf("the home directory has %v (err %v), want only .punch", entries, err)
	}
}

func TestCommandOfAnNPMGlobalIsNotTaken(t *testing.T) {
	for _, global := range []string{"demo", "@acme/demo"} {
		t.Run(global, func(t *testing.T) {
			m, _ := newNodeMachine(t, nodeRelease(t, "22.3.0", true))
			m.publish(demoRelease("1.0.0"))
			m.mustPunch("install", "node")
			m.npmInstall(global)
			m.expectFailure([]string{"install", "demo"}, "command demo", "npm", "npm uninstall -g "+global)
			m.expectGlobalPrints("demo", "22.3.0 demo")

			// npm's link may outlive its program, and is then nobody's.
			if err := os.RemoveAll(filepath.Join(m.app.Home, "lib", "node_modules", global)); err != nil {
				t.Fatal(err)
			}
			m.mustPunch("install", "demo")
			m.expectDemoPrints("demo 1.0.0")
		})
	}
}

func TestRemovingNodeKeepsNPMGlobalsAndSaysSo(t *testing.T) {
	for name, remove := range map[string]func(m *machine) result{
		"remove": func(m *machine) result { return m.mustPunch("remove", "node") },
		"prune": func(m *machine) result {
			writeFile(m.t, m.wantedList(), "[packages]\n")
			return m.mustPunch("sync", "--prune")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := newNodeMachine(t, nodeRelease(t, "22.3.0", true))
			m.mustPunch("install", "node")
			m.npmInstall("cowsay")
			m.npmInstall("@acme/tool")
			expectMentions(t, remove(m).stderr, "@acme/tool, cowsay", filepath.Join(m.app.Home, "lib", "node_modules"))
			m.expectNoCommand("node")
			m.expectListed()
			m.mustPunch("install", "node")
			m.expectGlobalPrints("cowsay", "22.3.0 cowsay")
		})
	}
}

func TestRemovingAnotherPackageSaysNothingOfNPMGlobals(t *testing.T) {
	m, _ := newNodeMachine(t, nodeRelease(t, "22.3.0", true))
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "node")
	m.mustPunch("install", "demo")
	m.npmInstall("cowsay")
	if r := m.mustPunch("remove", "demo"); r.stderr != "" {
		t.Errorf("said %q", r.stderr)
	}
}

// A user can replace the bundled npm with "npm install -g --force npm".
func TestNPMThatReplacedTheBundledOneCanBeGivenUpWithoutNode(t *testing.T) {
	m, _ := newNodeMachine(t, nodeRelease(t, "22.3.0", true))
	m.mustPunch("install", "node")
	global := filepath.Join(m.app.Home, "lib", "node_modules", "npm")
	writeFile(t, filepath.Join(global, "cli.js"), "")
	if err := os.Remove(m.command("npm")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../lib/node_modules/npm/cli.js", m.command("npm")); err != nil {
		t.Fatal(err)
	}
	m.mustPunch("remove", "node")
	m.expectFailure([]string{"install", "node"}, "command npm", "npm uninstall -g npm", "delete "+global)

	if err := os.RemoveAll(global); err != nil { // as told
		t.Fatal(err)
	}
	m.mustPunch("install", "node")
	m.npmInstall("cowsay")
	m.expectGlobalPrints("cowsay", "22.3.0 cowsay")
}
