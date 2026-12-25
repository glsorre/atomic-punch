package cli_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/cli"
	"github.com/glsorre/atomic-punch/internal/githubtest"
	"github.com/glsorre/atomic-punch/internal/recipe"
)

const demoRecipe = `
[github]
repo = "acme/demo"
tag = "v{version}"

[files]
macos-arm64 = "demo-mac"
linux-x86_64 = "demo-linux"
`

// machine is a user's machine with a Catalogue directory holding a "demo" Recipe.
type machine struct {
	t   *testing.T
	app cli.App
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	root := t.TempDir()
	catalogue := filepath.Join(root, "catalogue")
	writeFile(t, filepath.Join(catalogue, "demo.toml"), demoRecipe)
	home := filepath.Join(root, "home", ".punch")
	return &machine{t: t, app: cli.App{
		Home:       home,
		Catalogue:  catalogue,
		Platform:   recipe.MacOSARM64,
		SearchPath: "/usr/bin:" + filepath.Join(home, "bin"),
	}}
}

// publish replaces what the Upstream has released.
func (m *machine) publish(releases ...githubtest.Release) {
	m.app.GitHubURL = githubtest.Start(m.t, releases...)
}

// publishServing releases one demo version whose download is up to file. Its
// published checksum is that of content.
func (m *machine) publishServing(version, content string, file http.HandlerFunc) {
	m.t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /file", file)
	mux.HandleFunc("GET /repos/acme/demo/releases", func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprintf(w, `[{"tag_name":"v%s","assets":[{"name":"demo-mac","digest":"sha256:%x","browser_download_url":"http://%s/file"}]}]`,
			version, sha256.Sum256([]byte(content)), req.Host)
	})
	server := httptest.NewServer(mux)
	m.t.Cleanup(server.Close)
	m.app.GitHubURL = server.URL
}

// breakOff sends the start of a download and then calls interrupt.
func breakOff(interrupt func(req *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Length", "1000")
		fmt.Fprint(w, "#!/bin/sh\n")
		w.(http.Flusher).Flush()
		interrupt(req)
	}
}

type result struct {
	code           int
	stdout, stderr string
}

func (m *machine) punch(args ...string) result {
	m.t.Helper()
	var stdout, stderr bytes.Buffer
	m.app.Stdout, m.app.Stderr = &stdout, &stderr
	code := m.app.Run(m.t.Context(), args)
	return result{code, stdout.String(), stderr.String()}
}

func (m *machine) mustPunch(args ...string) result {
	m.t.Helper()
	r := m.punch(args...)
	if r.code != 0 {
		m.t.Fatalf("punch %v exited with %d: %s", args, r.code, r.stderr)
	}
	return r
}

// expectFailure runs punch and checks that it fails with a message containing
// every one of the given texts.
func (m *machine) expectFailure(args []string, messages ...string) {
	m.t.Helper()
	r := m.punch(args...)
	if r.code == 0 {
		m.t.Fatalf("punch %v succeeded, want a failure", args)
	}
	for _, message := range messages {
		if !strings.Contains(r.stderr, message) {
			m.t.Errorf("punch %v said %q, want a mention of %q", args, r.stderr, message)
		}
	}
}

func (m *machine) command(name string) string {
	return filepath.Join(m.app.Home, "bin", name)
}

func (m *machine) expectDemoPrints(want string) {
	m.t.Helper()
	out, err := exec.Command(m.command("demo")).Output()
	if err != nil {
		m.t.Fatalf("running demo: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != want {
		m.t.Errorf("demo printed %q, want %q", got, want)
	}
}

func (m *machine) expectListed(want ...string) {
	m.t.Helper()
	got := strings.Fields(m.mustPunch("list").stdout)
	if strings.Join(got, " ") != strings.Join(want, " ") {
		m.t.Errorf("punch list printed %v, want %v", got, want)
	}
}

func (m *machine) expectNothingActive() {
	m.t.Helper()
	if _, err := os.Lstat(m.command("demo")); !os.IsNotExist(err) {
		m.t.Errorf("the demo command exists (err %v), want it absent", err)
	}
	m.expectListed()
}

func demoRelease(version string) githubtest.Release {
	return githubtest.Release{Tag: "v" + version, Files: []githubtest.File{
		{Name: "demo-mac", Content: "#!/bin/sh\necho demo " + version + "\n"},
	}}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstalledPackageRunsAndIsListed(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"), demoRelease("1.2.0"))
	m.expectListed()
	m.mustPunch("install", "demo")
	m.expectDemoPrints("demo 1.2.0")
	m.expectListed("demo", "1.2.0")
}

func TestInstallingAgainPicksUpNewerRelease(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.mustPunch("install", "demo") // nothing new: still fine
	m.publish(demoRelease("1.0.0"), demoRelease("1.1.0"))
	m.mustPunch("install", "demo")
	m.expectDemoPrints("demo 1.1.0")
	m.expectListed("demo", "1.1.0")
}

func TestChecksumMismatchLeavesNothingActive(t *testing.T) {
	m := newMachine(t)
	bad := demoRelease("1.0.0")
	bad.Files[0].Digest = "sha256:" + strings.Repeat("0", 64)
	m.publish(bad)
	m.expectFailure([]string{"install", "demo"}, "demo", "checksum")
	m.expectNothingActive()

	// The rejected file must not be picked up by a later install either.
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.expectDemoPrints("demo 1.0.0")
}

func TestFailedInstallKeepsTheActiveVersion(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	bad := demoRelease("2.0.0")
	bad.Files[0].Digest = "sha256:" + strings.Repeat("0", 64)
	m.publish(demoRelease("1.0.0"), bad)
	m.expectFailure([]string{"install", "demo"}, "checksum")
	m.expectDemoPrints("demo 1.0.0")
	m.expectListed("demo", "1.0.0")
}

func TestFileWithoutPublishedChecksumIsRefused(t *testing.T) {
	m := newMachine(t)
	unverifiable := demoRelease("1.0.0")
	unverifiable.Files[0].NoDigest = true
	m.publish(unverifiable)
	m.expectFailure([]string{"install", "demo"}, "demo 1.0.0", "SHA-256")
	m.expectNothingActive()
}

func TestFailedDownloadLeavesNothingActive(t *testing.T) {
	m := newMachine(t)
	m.publishServing("1.0.0", "", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	})
	m.expectFailure([]string{"install", "demo"}, "502")
	m.expectNothingActive()
}

func TestPackageWithNoRecipeFailsClearly(t *testing.T) {
	m := newMachine(t)
	m.expectFailure([]string{"install", "nosuch"}, `no Recipe for "nosuch"`)
	m.expectFailure([]string{"install", "../demo"}, "not a valid Package name")
}

func TestInvalidRecipeIsReportedByFileName(t *testing.T) {
	m := newMachine(t)
	writeFile(t, filepath.Join(m.app.Catalogue, "broken.toml"), "[github")
	m.expectFailure([]string{"install", "broken"}, "broken.toml")
}

func TestPlatformWithNoUpstreamBuildFailsClearly(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))

	m.app.Platform = recipe.LinuxARM64 // not in the Recipe
	m.expectFailure([]string{"install", "demo"}, "demo", "no build", "linux-arm64")

	m.app.Platform = recipe.LinuxX8664 // in the Recipe, but not in the release
	m.expectFailure([]string{"install", "demo"}, "demo 1.0.0", "no build", "linux-x86_64")
	m.expectNothingActive()
}

func TestUpstreamWithNoReleasesFailsClearly(t *testing.T) {
	m := newMachine(t)
	m.publish()
	m.expectFailure([]string{"install", "demo"}, "demo", "no installable release")
}

func TestMissingCatalogueFailsClearly(t *testing.T) {
	m := newMachine(t)
	m.app.Catalogue = ""
	m.expectFailure([]string{"install", "demo"}, "PUNCH_CATALOGUE")
	m.app.Catalogue = "/nonexistent/catalogue"
	m.expectFailure([]string{"install", "demo"}, "/nonexistent/catalogue")
}

func TestCommandNotInstalledByPunchIsNotOverwritten(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	writeFile(t, m.command("demo"), "mine")
	m.expectFailure([]string{"install", "demo"}, m.command("demo"))
	if got, _ := os.ReadFile(m.command("demo")); string(got) != "mine" {
		t.Errorf("the user's file now holds %q", got)
	}
	m.expectListed()
}

func TestUserIsToldWhenBinIsNotOnPath(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	bin := filepath.Join(m.app.Home, "bin")
	if r := m.mustPunch("install", "demo"); strings.Contains(r.stderr, "PATH") {
		t.Errorf("mentioned PATH although it is set up: %q", r.stderr)
	}
	m.app.SearchPath = "/usr/bin:/bin"
	if r := m.mustPunch("install", "demo"); !strings.Contains(r.stderr, "PATH") || !strings.Contains(r.stderr, bin) {
		t.Errorf("got %q, want a note that %s is not on PATH", r.stderr, bin)
	}
}

func TestWrongUsageIsExplained(t *testing.T) {
	m := newMachine(t)
	for _, args := range [][]string{{}, {"frobnicate"}, {"install"}, {"install", "a", "b"}, {"list", "extra"}, {"remove"}, {"remove", "a", "b"}, {"rollback"}, {"rollback", "a", "b"}} {
		m.expectFailure(args, "Usage:")
	}
	if r := m.mustPunch("--help"); !strings.Contains(r.stdout, "Usage:") {
		t.Errorf("--help printed %q", r.stdout)
	}
}

func TestDamagedPackageIsRepairedByInstallingAgain(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	writeFile(t, m.command("demo"), "#!/bin/sh\necho dam")
	m.mustPunch("install", "demo")
	m.expectDemoPrints("demo 1.0.0")
}

func TestPackageWhoseFilesAreGoneIsNotListed(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	if err := os.RemoveAll(filepath.Join(m.app.Home, "packages")); err != nil {
		t.Fatal(err)
	}
	m.expectListed()
}

func TestPathEntryWithTrailingSlashCounts(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.app.SearchPath += "/"
	if r := m.mustPunch("install", "demo"); strings.Contains(r.stderr, "PATH") {
		t.Errorf("mentioned PATH although it is set up: %q", r.stderr)
	}
}

func TestInterruptedDownloadLeavesNothingBehind(t *testing.T) {
	tests := map[string]func(cancel func(), req *http.Request){
		"connection lost": func(func(), *http.Request) {},
		"user interrupts": func(cancel func(), req *http.Request) { cancel(); <-req.Context().Done() },
	}
	for name, interrupt := range tests {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			m.publishServing("1.0.0", "", breakOff(func(req *http.Request) { interrupt(cancel, req) }))
			m.app.Stdout, m.app.Stderr = io.Discard, io.Discard
			if code := m.app.Run(ctx, []string{"install", "demo"}); code == 0 {
				t.Error("install succeeded")
			}
			m.expectNothingActive()
			m.expectVersionsOnDisk()
		})
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
