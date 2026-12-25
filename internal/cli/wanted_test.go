package cli_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/githubtest"
)

func (m *machine) wantedList() string { return filepath.Join(m.app.Home, "punch.toml") }

func (m *machine) expectWantedList(want string) {
	m.t.Helper()
	got, err := os.ReadFile(m.wantedList())
	if err != nil && !os.IsNotExist(err) {
		m.t.Fatal(err)
	}
	if string(got) != want {
		m.t.Errorf("punch.toml holds:\n%s\nwant:\n%s", got, want)
	}
}

func TestInstallPicksTheNewestVersionWithinTheTrack(t *testing.T) {
	tests := map[string]struct{ version, track string }{
		"demo":        {"23.0.0", "latest"},
		"demo@latest": {"23.0.0", "latest"},
		"demo@22":     {"22.10.0", "22"},
		"demo@22.3":   {"22.3.1", "22.3"},
		"demo@22.3.0": {"22.3.0", "22.3.0"},
		"demo@2":      {"2.0.0", "2"}, // not 22 or 23
	}
	for argument, want := range tests {
		t.Run(argument, func(t *testing.T) {
			m := newMachine(t)
			m.publish(demoRelease("2.0.0"), demoRelease("22.3.0"), demoRelease("22.3.1"),
				demoRelease("22.10.0"), demoRelease("22.9.0"), demoRelease("23.0.0"))
			m.mustPunch("install", argument)
			m.expectDemoPrints("demo " + want.version)
			m.expectListed("demo", want.version)
			m.expectWantedList("[packages]\ndemo = \"" + want.track + "\"\n")
		})
	}
}

func TestVersionThatDoesNotExistFailsClearly(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"), demoRelease("1.0.1"))
	m.expectFailure([]string{"install", "demo@1.0.2"}, "demo has no installable release 1.0.2", "newest is 1.0.1")
	m.expectFailure([]string{"install", "demo@2"}, "demo has no installable release 2.x", "newest is 1.0.1")
	for _, invalid := range []string{"", "v1", "1.x", "1..0", "../1"} {
		m.expectFailure([]string{"install", "demo@" + invalid}, "not a version")
	}
	m.expectNothingActive()
	m.expectWantedList("")
}

// expectVersionsOnDisk checks which versions of demo are kept, whether active
// or not.
func (m *machine) expectVersionsOnDisk(want ...string) {
	m.t.Helper()
	entries, err := os.ReadDir(filepath.Join(m.app.Home, "packages", "demo"))
	if err != nil && !os.IsNotExist(err) {
		m.t.Fatal(err)
	}
	var got []string
	for _, entry := range entries {
		if entry.IsDir() {
			got = append(got, entry.Name())
		}
	}
	if !slices.Equal(got, want) {
		m.t.Errorf("versions %v are on disk, want %v", got, want)
	}
}

func badChecksum(r githubtest.Release) githubtest.Release {
	r.Files[0].Digest = "sha256:" + strings.Repeat("0", 64)
	return r
}

func TestInstallingAnotherVersionKeepsExactlyOnePrevious(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"), demoRelease("2.0.0"), demoRelease("3.0.0"))
	steps := []struct {
		argument, active, track string
		onDisk                  []string
	}{
		{"demo@1", "1.0.0", "1", []string{"1.0.0"}},
		{"demo@2.0.0", "2.0.0", "2.0.0", []string{"1.0.0", "2.0.0"}},
		{"demo", "3.0.0", "latest", []string{"2.0.0", "3.0.0"}},
		{"demo@3", "3.0.0", "3", []string{"2.0.0", "3.0.0"}}, // only the Track changes
		{"demo@2", "2.0.0", "2", []string{"2.0.0", "3.0.0"}},
		{"demo@1.0.0", "1.0.0", "1.0.0", []string{"1.0.0", "2.0.0"}},
	}
	for _, step := range steps {
		m.mustPunch("install", step.argument)
		m.expectDemoPrints("demo " + step.active)
		m.expectListed("demo", step.active)
		m.expectVersionsOnDisk(step.onDisk...)
		m.expectWantedList("[packages]\ndemo = \"" + step.track + "\"\n")
	}
}

func TestFailedInstallKeepsVersionsAndWantedList(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"), demoRelease("2.0.0"), badChecksum(demoRelease("3.0.0")))
	m.mustPunch("install", "demo@1")
	m.mustPunch("install", "demo@2")
	m.expectFailure([]string{"install", "demo"}, "checksum")
	m.expectFailure([]string{"install", "demo@4"}, "no installable release")
	m.expectDemoPrints("demo 2.0.0")
	m.expectVersionsOnDisk("1.0.0", "2.0.0")
	m.expectWantedList("[packages]\ndemo = \"2\"\n")
}

func TestInstallThatCannotBeRecordedChangesNothing(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"), demoRelease("2.0.0"))
	m.mustPunch("install", "demo@1")

	writeFile(t, m.wantedList(), "[packages\n")
	r := m.punch("install", "demo")
	if r.code == 0 || !strings.Contains(r.stderr, m.wantedList()) || strings.Contains(r.stderr, "Downloading") {
		t.Errorf("got exit code %d and %q, want a failure about punch.toml before any download", r.code, r.stderr)
	}
	m.expectDemoPrints("demo 1.0.0")
	m.expectWantedList("[packages\n")
}

// breakWantedListDuringDownload publishes a demo version whose download makes
// punch.toml invalid.
func (m *machine) breakWantedListDuringDownload(version, content string) {
	m.t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/file" {
			writeFile(m.t, m.wantedList(), "[packages\n")
			fmt.Fprint(w, content)
			return
		}
		fmt.Fprintf(w, `[{"tag_name":"v%s","assets":[{"name":"demo-mac","digest":"sha256:%x","browser_download_url":"http://%s/file"}]}]`,
			version, sha256.Sum256([]byte(content)), req.Host)
	}))
	m.t.Cleanup(server.Close)
	m.app.GitHubURL = server.URL
}

func TestWantedListThatBreaksDuringTheDownloadKeepsTheActiveVersion(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.breakWantedListDuringDownload("2.0.0", script("demo 2.0.0"))
	m.expectFailure([]string{"install", "demo"}, m.wantedList())
	m.expectDemoPrints("demo 1.0.0")
	m.expectVersionsOnDisk("1.0.0")
	m.expectWantedList("[packages\n")

	// With no active version to keep, nothing may be left.
	if err := os.Remove(m.wantedList()); err != nil {
		t.Fatal(err)
	}
	m.mustPunch("remove", "demo")
	m.expectFailure([]string{"install", "demo"}, m.wantedList())
	m.expectNothingActive()
	m.expectVersionsOnDisk()
}

func TestFailedReinstallKeepsTheActiveFiles(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.breakWantedListDuringDownload("1.0.0", script("republished"))
	m.expectFailure([]string{"install", "demo"}, m.wantedList())
	m.expectDemoPrints("demo 1.0.0")
}

func TestVersionThatWasNeverActiveIsNotKeptAsPrevious(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"), demoRelease("2.0.0"))
	m.mustPunch("install", "demo@1")
	// As if punch had been killed just before it made the version active.
	if err := os.Remove(filepath.Join(m.app.Home, "packages", "demo", "current")); err != nil {
		t.Fatal(err)
	}
	m.mustPunch("install", "demo")
	m.expectVersionsOnDisk("2.0.0")
}

func TestHandWrittenPartsOfTheWantedListSurvive(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	const before, after = "# Mine\nsetting = 1\n\n[packages]\n# Editors\nneovim = \"latest\" # best\n", "\n[more]\nx = [1,\n  2] # two\n"
	writeFile(t, m.wantedList(), before+after)
	m.mustPunch("install", "demo@1")
	m.expectWantedList(before + "demo = \"1\"\n" + after)
	m.mustPunch("remove", "demo")
	m.expectWantedList(before + after)
}

func TestRemoveDeletesThePackageAndLeavesOthers(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", archiveRecipe(".zip", `other = "other"`))
	m.publish(archiveRelease("1.0.0", ".zip", zipball(t, entry{name: "other", mode: 0o755, content: script("other")})))
	m.mustPunch("install", "other")
	writeFile(t, m.command("mine"), "mine")

	m.addRecipe("demo", bundledRecipe)
	m.publish(
		archiveRelease("1.0.0", ".tar.gz", tarball(t, bundledEntries("1.0.0")...)),
		archiveRelease("2.0.0", ".tar.gz", tarball(t, bundledEntries("2.0.0")...)))
	m.mustPunch("install", "demo@1")
	m.mustPunch("install", "demo@2")

	m.app.Catalogue = "" // removing needs no Recipe
	if r := m.mustPunch("remove", "demo"); r.stdout != "Removed demo\n" || r.stderr != "" {
		t.Errorf("printed %q and %q", r.stdout, r.stderr)
	}
	m.expectNoCommand("demo")
	for _, path := range []string{manPage, bashCompletion, zshCompletion, fishCompletion} {
		m.expectNotShared(path)
	}
	if _, err := os.Lstat(filepath.Join(m.app.Home, "packages", "demo")); !os.IsNotExist(err) {
		t.Errorf("the Package's files are still there (err %v)", err)
	}
	m.expectListed("other", "1.0.0")
	m.expectPrints("other", "other")
	m.expectWantedList("[packages]\nother = \"latest\"\n")
	if _, err := os.Stat(m.command("mine")); err != nil {
		t.Errorf("the user's own command is gone: %v", err)
	}
	m.expectFailure([]string{"remove", "demo"}, "demo is not installed")
}

func TestRemovingAPackageThatIsNotInstalledFailsClearly(t *testing.T) {
	m := newMachine(t)
	m.expectFailure([]string{"remove", "demo"}, "demo is not installed")
	m.expectFailure([]string{"remove", ".."}, "not a valid Package name")

	m.publish(badChecksum(demoRelease("1.0.0")))
	m.expectFailure([]string{"install", "demo"}, "checksum")
	m.expectFailure([]string{"remove", "demo"}, "demo is not installed")

	// As after copying the file from another machine.
	const copied = "[packages]\ndemo = \"1\"\n"
	writeFile(t, m.wantedList(), copied)
	m.expectFailure([]string{"remove", "demo"}, "demo is not installed", m.wantedList())
	m.expectWantedList(copied)
}

func TestRemoveThatCannotBeRecordedChangesNothing(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	writeFile(t, m.wantedList(), "[packages\n")
	m.expectFailure([]string{"remove", "demo"}, m.wantedList())
	m.expectDemoPrints("demo 1.0.0")
	m.expectListed("demo", "1.0.0")
}
