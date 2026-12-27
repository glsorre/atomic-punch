package cli_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/githubtest"
	"github.com/glsorre/atomic-punch/internal/sitetest"
)

func TestOutdatedListsWhatUpgradeWouldInstall(t *testing.T) {
	tests := map[string]string{ // what it lists
		"demo":       "demo  1.0.0  3.0.0\n",
		"demo@1":     "demo  1.0.0  1.10.0\n",
		"demo@1.0.0": "",
	}
	for argument, want := range tests {
		t.Run(argument, func(t *testing.T) {
			m := newMachine(t)
			m.publish(demoRelease("1.0.0"))
			m.mustPunch("install", argument)
			m.publish(demoRelease("1.0.0"), demoRelease("1.10.0"), demoRelease("3.0.0"))
			m.expectOutdated(want)
		})
	}
}

// expectOutdated checks what punch outdated lists, and that it says so if that is
// nothing.
func (m *machine) expectOutdated(want string) {
	m.t.Helper()
	wantSaid := ""
	if want == "" {
		wantSaid = "Nothing to upgrade\n"
	}
	if r := m.mustPunch("outdated"); r.stdout != want || r.stderr != wantSaid {
		m.t.Errorf("printed %q and said %q, want %q and %q", r.stdout, r.stderr, want, wantSaid)
	}
}

func TestOutdatedReportsWhatItCannotCheckAndListsTheOthers(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	m.publish(withOther(demoRelease("2.0.0"), "other 2.0.0"))
	m.addRecipe("demo", "[github")

	r := m.punch("outdated")
	if want := "other  1.0.0  2.0.0\n"; r.code != 1 || r.stdout != want {
		t.Errorf("exited with %d and printed %q, want 1 and %q", r.code, r.stdout, want)
	}
	expectSaid(t, r, "cannot upgrade demo", "demo.toml", "punch: could not check 1 of 2 Packages")

	m.addRecipe("other", "[github")
	r = m.punch("outdated")
	expectSaid(t, r, "could not check 2 of 2 Packages")
	if r.code != 1 || r.stdout != "" || strings.Contains(r.stderr, "Nothing to upgrade") {
		t.Errorf("exited with %d, printed %q and said %q", r.code, r.stdout, r.stderr)
	}
}

func TestOutdatedSaysIfNothingIsInstalled(t *testing.T) {
	m := newMachine(t)
	if r := m.mustPunch("outdated"); r.stdout != "" || r.stderr != "Nothing is installed\n" {
		t.Errorf("printed %q and said %q", r.stdout, r.stderr)
	}
}

func TestOutdatedOnlyNotesANewerVersionWithNoBuildForThisPlatform(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.publish(demoRelease("1.0.0"), githubtest.Release{Tag: "v2.0.0", Files: []githubtest.File{{Name: "demo-linux", Content: "linux"}}})
	r := m.mustPunch("outdated")
	if want := "demo stays at 1.0.0: 2.0.0 has no build for macos-arm64\nNothing to upgrade\n"; r.stdout != "" || r.stderr != want {
		t.Errorf("printed %q and said %q, want only %q said", r.stdout, r.stderr, want)
	}
}

func TestOutdatedTellsIfAnOverrideIsTheReason(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("1.0.0"), forkRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.addPersonal("demo", forkRecipe)
	m.expectOutdated("demo  1.0.0  1.0.0  from your Personal Catalogue\n")
	m.mustPunch("upgrade")
	m.expectOutdated("")

	m.github.SetReleases(demoRelease("1.0.0"), forkRelease("1.1.0"), forkRelease("1.0.0"))
	m.expectOutdated("demo  1.0.0  1.1.0\n") // an ordinary upgrade

	if err := os.Remove(filepath.Join(m.personal, "demo.toml")); err != nil {
		t.Fatal(err)
	}
	m.expectOutdated("demo  1.0.0  1.0.0  from the Shared Catalogue\n")
}

// Only Rust's manifest tells which files there are.
func TestRustReleaseWithNoBuildForThisPlatformIsNotOutdated(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("rust", rustRecipe)
	m.app.RustURL = sitetest.StartRust(t, rustRelease(t, "1.100.0", "aarch64-apple-darwin")).URL
	m.mustPunch("install", "rust")
	m.app.RustURL = sitetest.StartRust(t, rustRelease(t, "1.101.0", "aarch64-unknown-linux-gnu")).URL

	const note = "rust stays at 1.100.0: 1.101.0 has no build for macos-arm64"
	m.expectFailure([]string{"upgrade"}, "no build")
	if r := m.mustPunch("outdated"); r.stdout != "" || r.stderr != note+"\nNothing to upgrade\n" {
		t.Errorf("printed %q and said %q", r.stdout, r.stderr)
	}
	v := m.view()
	v.WaitForText("1 installed, all up to date")
	v.WaitForText(note)
}

func TestOutdatedRefreshesTheCatalogueButChangesNoPackage(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.release(demoRelease("2.0.0"), demoRelease("1.0.0"))
	list := readFile(t, m.wantedList())
	m.expectOutdated("") // the local copy is recent
	if r := m.mustPunch("outdated", "--refresh"); r.stdout != "demo  1.0.0  2.0.0\n" {
		t.Errorf("printed %q", r.stdout)
	}
	m.expectDemoPrints("demo 1.0.0")
	m.expectListed("demo", "1.0.0")
	m.expectVersionsOnDisk("1.0.0")
	m.expectWantedList(list)

	m.mustPunch("upgrade")
	m.mustPunch("rollback", "demo")
	m.expectOutdated("") // upgrade would not return to 2.0.0
	m.release(demoRelease("2.1.0"), demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(61 * time.Minute)
	m.expectOutdated("demo  1.0.0  2.1.0\n")
}

func TestOutdatedReportsAReleaseWhoseChecksumsCannotBeFetched(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("rust", rustRecipe)
	m.app.RustURL = sitetest.StartRust(t, rustRelease(t, "1.100.0", "aarch64-apple-darwin")).URL
	m.mustPunch("install", "rust")
	site := sitetest.StartRust(t, rustRelease(t, "1.101.0", "aarch64-apple-darwin")).URL
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/dist/") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		http.Redirect(w, req, site+req.URL.RequestURI(), http.StatusFound)
	}))
	t.Cleanup(server.Close)
	m.app.RustURL = server.URL
	m.expectFailure([]string{"outdated"}, "cannot upgrade rust", "checksums of rust 1.101.0", "502", "could not check 1 of 1 Packages")
}

func TestOutdatedListsPackagesInOrder(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.mustPunch("install", "other")
	m.mustPunch("install", "demo")
	m.publish(withOther(demoRelease("2.0.0"), "other 2.0.0"))
	m.expectOutdated("demo   1.0.0  2.0.0\nother  1.0.0  2.0.0\n")
}

func TestOutdatedAgreesWithUpgradeAfterARollbackThatWasKilled(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("2.0.0"), forkRelease("2.0.0"))
	m.mustPunch("install", "demo")
	// As if punch had been killed just before it made the previous version active.
	m.symlink("2.0.0", "skipped")
	m.symlink("2.0.0", "unfinished")
	m.addPersonal("demo", forkRecipe)
	m.expectOutdated("demo  2.0.0  2.0.0  from your Personal Catalogue\n")
	if _, err := os.Lstat(filepath.Join(m.app.Home, "packages", "demo", "unfinished")); err != nil {
		t.Errorf("the switch was finished, which changes links: %v", err)
	}
	if r := m.mustPunch("upgrade"); r.stdout != "Replaced demo 2.0.0 by 2.0.0 from your Personal Catalogue\n" {
		t.Errorf("printed %q", r.stdout)
	}
}
