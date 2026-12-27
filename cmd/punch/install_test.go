package main_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/githubtest"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

// These tests run the real install script and real punch programs as a user
// does, on a machine whose GitHub and Shared Catalogue are fakes.

const (
	repo          = "glsorre/atomic-punch"
	installScript = "../../install.sh"
)

type cleanMachine struct {
	t            *testing.T
	home         string
	tools        string // directory of programs that take precedence over the system's
	github       *githubtest.Server
	published    string // directory with the published Shared Catalogue
	catalogueURL string
	recipes      map[string]string // the Shared Catalogue's Recipes besides the one for punch
}

func newCleanMachine(t *testing.T) *cleanMachine {
	t.Helper()
	m := &cleanMachine{t: t, home: t.TempDir(), tools: t.TempDir(), published: t.TempDir(), github: githubtest.StartServer(t), recipes: map[string]string{}}
	server := httptest.NewServer(http.FileServer(http.Dir(m.published)))
	t.Cleanup(server.Close)
	m.catalogueURL = server.URL + "/catalogue.json"
	return m
}

// build returns the content of the file that program builds.
func (m *cleanMachine) build(version string) string {
	m.t.Helper()
	program, err := os.ReadFile(m.program(version))
	if err != nil {
		m.t.Fatal(err)
	}
	return string(program)
}

// program builds a punch program of the given version, as the release workflow
// does but for where its Shared Catalogue is, and returns its path.
func (m *cleanMachine) program(version string) string {
	m.t.Helper()
	path := filepath.Join(m.t.TempDir(), "punch")
	flags := fmt.Sprintf("-X main.version=%s -X main.sharedCatalogueURL=%s", version, m.catalogueURL)
	build := exec.Command("go", "build", "-ldflags", flags, "-o", path, ".")
	if out, err := build.CombinedOutput(); err != nil {
		m.t.Fatalf("building punch: %v\n%s", err, out)
	}
	return path
}

// punchRelease has program for this platform, and its checksum in SHA256SUMS.
func punchRelease(version, program string) githubtest.Release {
	name := "punch-" + string(recipe.CurrentPlatform())
	return githubtest.Release{Repo: repo, Tag: "v" + version, Files: []githubtest.File{
		{Name: name, Content: program},
		{Name: "SHA256SUMS", Content: fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(program)), name)},
	}}
}

// release publishes these on GitHub and, with this repository's own Recipe for
// punch and those in recipes, in the Shared Catalogue.
func (m *cleanMachine) release(releases ...githubtest.Release) {
	m.t.Helper()
	m.github.SetReleases(releases...)
	text, err := os.ReadFile("../../catalogue/punch.toml")
	if err != nil {
		m.t.Fatal(err)
	}
	recipes := m.t.TempDir()
	if err := os.WriteFile(filepath.Join(recipes, "punch.toml"), text, 0o644); err != nil {
		m.t.Fatal(err)
	}
	for name, text := range m.recipes {
		if err := os.WriteFile(filepath.Join(recipes, name+".toml"), []byte(text), 0o644); err != nil {
			m.t.Fatal(err)
		}
	}
	if err := catalogue.Publish(m.t.Context(), upstream.Client{GitHubURL: m.github.URL}, recipes, m.published); err != nil {
		m.t.Fatal(err)
	}
}

// tool puts a shell script called name first on the PATH.
func (m *cleanMachine) tool(name, script string) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.tools, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		m.t.Fatal(err)
	}
}

func (m *cleanMachine) run(program string, args ...string) (output string, err error) {
	m.t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Env = []string{
		"HOME=" + m.home,
		"PATH=" + m.tools + ":" + os.Getenv("PATH"),
		"TMPDIR=" + m.t.TempDir(),
		"PUNCH_RELEASE_URL=" + m.github.URL + "/download/" + repo + "/v1.0.0",
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (m *cleanMachine) mustRun(program string, args ...string) string {
	m.t.Helper()
	out, err := m.run(program, args...)
	if err != nil {
		m.t.Fatalf("%s %v: %v\n%s", program, args, err, out)
	}
	return out
}

// punch is the installed program.
func (m *cleanMachine) punch() string { return filepath.Join(m.home, ".punch", "bin", "punch") }

func (m *cleanMachine) expectVersion(want string) {
	m.t.Helper()
	if got := m.mustRun(m.punch(), "--version"); got != "punch "+want+"\n" {
		m.t.Errorf("punch --version printed %q, want version %s", got, want)
	}
	if got := strings.Fields(m.mustRun(m.punch(), "list")); strings.Join(got, " ") != "punch "+want {
		m.t.Errorf("punch list printed %q, want punch %s", got, want)
	}
}

// expectRefusal runs the install script, which must fail with the given texts
// and leave nothing behind.
func (m *cleanMachine) expectRefusal(want ...string) {
	m.t.Helper()
	out, err := m.run("sh", installScript)
	if err == nil {
		m.t.Fatalf("the install script succeeded, want a failure:\n%s", out)
	}
	for _, text := range want {
		if !strings.Contains(out, text) {
			m.t.Errorf("the install script said %q, want a mention of %q", out, text)
		}
	}
	entries, err := os.ReadDir(m.home)
	if err != nil {
		m.t.Fatal(err)
	}
	if len(entries) > 0 {
		m.t.Errorf("the install script left %v in the home directory", entries)
	}
}

func TestPunchIsInstalledByTheScriptAndReplacesItself(t *testing.T) {
	m := newCleanMachine(t)
	first := punchRelease("1.0.0", m.build("1.0.0"))
	m.release(first)
	m.tool("sudo", `echo "sudo was used"; exit 1`)

	out := m.mustRun("sh", installScript)
	if want := `export PATH="` + filepath.Dir(m.punch()) + `:$PATH"`; !strings.Contains(out, want) {
		t.Errorf("the install script said %q, want the PATH entry %s", out, want)
	}
	if strings.Contains(out, "sudo") {
		t.Errorf("the install script used sudo: %q", out)
	}
	m.expectVersion("1.0.0")
	list, err := os.ReadFile(filepath.Join(m.home, ".punch", "punch.toml"))
	if err != nil || !strings.Contains(string(list), `punch = "latest"`) {
		t.Errorf("the Wanted List is %q (err %v), want punch on it", list, err)
	}

	m.release(punchRelease("1.1.0", m.build("1.1.0")), first)
	m.mustRun(m.punch(), "upgrade", "punch", "--refresh")
	m.expectVersion("1.1.0")
	m.mustRun(m.punch(), "rollback", "punch")
	m.expectVersion("1.0.0")

	// Running the script again gets the newest version, even if the local copy of
	// the Shared Catalogue is recent but does not have it.
	m.release(punchRelease("1.2.0", m.build("1.2.0")), first)
	m.mustRun("sh", installScript)
	m.expectVersion("1.2.0")
}

func TestInstallScriptRejectsAFileThatDoesNotMatchItsChecksum(t *testing.T) {
	m := newCleanMachine(t)
	bad := punchRelease("1.0.0", "#!/bin/sh\ntouch \"$HOME/ran\"\n")
	bad.Files[0].Content += "# swapped"
	m.github.SetReleases(bad)
	m.expectRefusal("checksum")
}

func TestInstallScriptRejectsAFileWithoutAChecksum(t *testing.T) {
	m := newCleanMachine(t)
	bad := punchRelease("1.0.0", "#!/bin/sh\ntouch \"$HOME/ran\"\n")
	bad.Files[1].Content = strings.Repeat("0", 64) + "  punch-other\n"
	m.github.SetReleases(bad)
	m.expectRefusal("checksum")
}

func TestInstallScriptRefusesUnsupportedPlatforms(t *testing.T) {
	tests := map[string]struct {
		system, machine, ldd string
		want                 string
	}{
		"Intel Mac":  {"Darwin", "x86_64", "exit 1", "Darwin x86_64"},
		"32-bit ARM": {"Linux", "armv7l", "echo GNU libc", "Linux armv7l"},
		"FreeBSD":    {"FreeBSD", "amd64", "exit 1", "FreeBSD amd64"},
		"musl":       {"Linux", "x86_64", "echo 'musl libc (x86_64)' >&2; exit 1", "musl"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			m := newCleanMachine(t)
			m.tool("uname", fmt.Sprintf(`case "$1" in -s) echo %s ;; -m) echo %s ;; esac`, test.system, test.machine))
			m.tool("ldd", test.ldd)
			m.tool("sysctl", "echo 0") // not translated by Rosetta
			m.expectRefusal("not supported", test.want)
			if n := m.github.Downloads(); n > 0 {
				t.Errorf("%d files were downloaded", n)
			}
		})
	}
}

func TestUpgradingPunchAsToldMakesARecipeUsable(t *testing.T) {
	m := newCleanMachine(t)
	name := "demo-" + string(recipe.CurrentPlatform())
	demo := githubtest.Release{Repo: "acme/demo", Tag: "v1.0.0", Files: []githubtest.File{{Name: name, Content: "#!/bin/sh\necho works\n"}}}
	m.recipes["demo"] = "minimum-punch = \"1.1.0\"\n[github]\nrepo = \"acme/demo\"\ntag = \"v{version}\"\n" +
		"[files]\n" + string(recipe.CurrentPlatform()) + " = \"" + name + "\"\n"
	first := punchRelease("1.0.0", m.build("1.0.0"))
	m.release(first, demo)
	m.mustRun("sh", installScript)

	out, err := m.run(m.punch(), "install", "demo")
	if want := "needs punch 1.1.0 or later, and this is 1.0.0. Run punch upgrade punch,"; err == nil || !strings.Contains(out, want) {
		t.Fatalf("installing demo said %q (err %v), want %q", out, err, want)
	}

	m.release(punchRelease("1.1.0", m.build("1.1.0")), first, demo)
	m.mustRun(m.punch(), "upgrade", "punch", "--refresh")
	m.mustRun(m.punch(), "install", "demo")
	if out := m.mustRun(filepath.Join(m.home, ".punch", "bin", "demo")); out != "works\n" {
		t.Errorf("demo printed %q", out)
	}
}
