package cli_test

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/githubtest"
)

// These tests change Packages from the full-screen view.

// expectReport opens the report on the last change, which must have each of the
// lines of a command's output, and closes it again.
func (v *view) expectReport(output string) {
	v.t.Helper()
	v.Press("o")
	v.WaitForText("esc close")
	squeeze := func(text string) string { return strings.Join(strings.Fields(text), "") }
	screen := squeeze(v.Text()) // long lines are wrapped, even within a path
	for line := range strings.Lines(strings.ReplaceAll(output, "punch: ", "")) {
		if !strings.Contains(screen, squeeze(line)) {
			v.t.Errorf("the view does not say %q:\n%s", line, v.Text())
		}
	}
	v.Press("o")
	v.WaitForNoText("esc close")
}

// badRelease is one whose file does not match the published checksum.
func badRelease(version string) githubtest.Release {
	bad := demoRelease(version)
	bad.Files[0].Digest = "sha256:" + strings.Repeat("0", 64)
	return bad
}

func TestViewInstallsAPackageFoundBySearch(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	v := m.view()
	v.Press("/de")
	v.waitForLine("demo 1.0.0")
	v.Press(keyEnter + "i")
	v.waitForLine("demo 1.0.0 installed 1.0.0")
	v.WaitForText("Installed demo 1.0.0")
	v.Press(keyEscape)
	v.waitForLine("demo 1.0.0 latest")
	v.WaitForText("1 installed, all up to date")
	v.Press("q")
	v.waitForExit(0)
	m.expectDemoPrints("demo 1.0.0")
}

func TestViewDoesNotInstallOverTheTrackOfAnInstalledPackage(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.mustPunch("install", "demo@1")
	v := m.view()
	v.WaitForText("all up to date")
	v.Press("/demo" + keyEnter)
	v.WaitForText("u upgrade")
	v.WaitForNoText("i install ")
	v.Press("iu") // only u does anything
	v.WaitForText("demo 1.0.0 is up to date")
	v.Press(keyEscape)
	v.waitForLine("demo 1.0.0 1.x")
}

func TestViewUpgradesOnePackage(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	m.release(withOther(demoRelease("2.0.0"), "other 2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	v := m.view()
	v.WaitForText("2 outdated")
	v.Press(keyDown + "u")
	v.waitForLine("other 2.0.0 latest")
	v.WaitForText("Upgraded other from 1.0.0 to 2.0.0")
	v.WaitForText("2 installed, 1 outdated")
	v.waitForLine("demo 1.0.0 latest 2.0.0 available")
	m.expectPrints("other", "other 2.0.0")
	m.expectDemoPrints("demo 1.0.0")
}

func TestViewUpgradesAllPackages(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	m.release(withOther(demoRelease("2.0.0"), "other 2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	v := m.view()
	v.WaitForText("2 outdated")
	v.Press("U")
	v.waitForLine("demo 2.0.0 latest")
	v.waitForLine("other 2.0.0 latest")
	v.WaitForText("2 installed, all up to date")
	v.expectReport("Upgraded demo from 1.0.0 to 2.0.0\nUpgraded other from 1.0.0 to 2.0.0\n")
	m.expectDemoPrints("demo 2.0.0")
	m.expectPrints("other", "other 2.0.0")
}

func TestViewRemovesAPackageOnceConfirmed(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	v := m.view()
	v.WaitForText("all up to date")
	for _, key := range []string{"n", "q", "x", keyEnter} { // none of them confirms, or quits
		v.Press("x")
		v.WaitForText("Remove demo?")
		v.Press(key)
		v.WaitForNoText("Remove demo?")
	}
	v.waitForLine("demo 1.0.0 latest")
	m.expectDemoPrints("demo 1.0.0")

	v.Press("x")
	v.WaitForText("Remove demo?")
	v.Press("y")
	v.WaitForText("Nothing is installed")
	v.WaitForText("Removed demo")
	m.expectNothingActive()
}

func TestViewShowsProgressAndStaysUsableDuringAChange(t *testing.T) {
	t.Parallel()
	m := newMachine(t)
	content := demoRelease("1.0.0").Files[0].Content + strings.Repeat("#", 3e6)
	proceed := make(chan struct{})
	m.publishServing("1.0.0", content, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(content)))
		for _, part := range []string{content[:1e6], content[1e6:2e6]} {
			fmt.Fprint(w, part)
			w.(http.Flusher).Flush()
			time.Sleep(150 * time.Millisecond) // more than the view waits between updates
		}
		select {
		case <-proceed:
			fmt.Fprint(w, content[2e6:])
		case <-req.Context().Done():
		}
	})
	writeFile(t, filepath.Join(m.app.Catalogue, "other.toml"), otherRecipe)
	v := m.view()
	v.Press("/")
	v.waitForLine("other")
	v.Press(keyEnter + "i")
	v.WaitForText("Installing demo…")
	v.WaitForText("Downloading http://")
	v.WaitForText("of 3.0 MB (")

	v.Press(keyDown)
	v.WaitForText("> other")
	v.WaitForNoText("i install") // one change at a time
	v.Press("i/oth")
	v.WaitForText("Search: oth")
	v.WaitForNoText("> demo")
	v.WaitForText("Installing demo…")
	close(proceed)
	v.WaitForText("Installed demo 1.0.0")
	v.WaitForNoText("Installing")
	v.Press(keyEscape)
	v.waitForLine("demo 1.0.0 latest")
	m.expectListed("demo", "1.0.0")
}

func TestViewShowsAChecksumMismatchAsTheCommandDoes(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.release(badRelease("2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	said := m.punch("upgrade", "demo")
	if said.code == 0 || !strings.Contains(said.stderr, "checksum mismatch") {
		t.Fatalf("punch upgrade exited with %d and said %q", said.code, said.stderr)
	}
	v := m.view()
	v.WaitForText("1 outdated")
	v.Press("u")
	v.WaitForText("checksum mismatch")
	v.expectReport(said.stderr)
	v.waitForLine("demo 1.0.0 latest 2.0.0 available")
	m.expectDemoPrints("demo 1.0.0")

	all := m.punch("upgrade")
	v.Press("U")
	v.WaitForText("upgrade failed for 1 of 1 Packages")
	v.expectReport(all.stderr)

	v.Press(keyEscape) // dismisses it
	v.WaitForNoText("failed")
}

func TestViewShowsACommandConflictAsTheCommandDoes(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("rival", otherRecipe+"[commands]\ndemo = \"rival\"\n")
	m.mustPunch("install", "demo")
	said := m.punch("install", "rival")
	if !strings.Contains(said.stderr, "belongs to the Package demo") {
		t.Fatalf("punch install said %q", said.stderr)
	}
	v := m.view()
	v.Press("/rival")
	v.waitForLine("rival in the Personal Catalogue")
	v.Press(keyEnter + "i")
	v.WaitForText("belongs to the Package demo")
	v.expectReport(said.stderr)
	m.expectListed("demo", "1.0.0")
}

func TestViewHasAllOutputOfAChangeOnASmallScreen(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.app.SearchPath = "/usr/bin" // so that install explains the PATH
	v := m.open(t.Context(), 60, 12)
	v.Press("/demo")
	v.waitForLine("demo 1.0.0")
	v.Press(keyEnter + "i")
	v.WaitForText("press o to read all")
	v.waitForLine("demo 1.0.0 installed 1.0.0") // the list keeps its place
	v.Press("o")
	v.WaitForText("Downloading")
	v.WaitForNoText("is not on your PATH")
	v.Press(strings.Repeat(keyDown, 50))
	v.WaitForText("  export")
	v.WaitForNoText("Downloading")
	v.Press(keyEscape)
	v.waitForLine("demo 1.0.0 installed 1.0.0")
	v.Press("q")
	v.waitForExit(0)
}

func TestQuittingTheViewDuringAnUpgradeKeepsTheActiveVersion(t *testing.T) {
	t.Parallel()
	for name, key := range map[string]string{"q": "q", "Ctrl-C": keyCtrlC} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t)
			m.publish(demoRelease("1.0.0"))
			m.mustPunch("install", "demo")
			m.publishServing("2.0.0", "never sent", breakOff(func(req *http.Request) { <-req.Context().Done() }))
			v := m.view()
			v.WaitForText("1 outdated")
			v.Press("u")
			v.WaitForText("Downloading")
			v.Press(key)
			v.waitForExit(1)
			if got := v.stderr.String(); !strings.Contains(got, "upgrading demo was cut short") {
				t.Errorf("said %q, want that the upgrade is not done", got)
			}
			m.expectDemoPrints("demo 1.0.0")
			m.expectListed("demo", "1.0.0")

			m.publish(demoRelease("2.0.0"))
			m.mustPunch("upgrade")
			m.expectDemoPrints("demo 2.0.0")
		})
	}
}

func TestViewDoesNotRefreshTheCatalogueTwiceForAnEarlyChange(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.release(demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	proceed := make(chan struct{})
	m.stall(proceed)
	before := m.requests.Load()
	v := m.view()
	v.WaitForText("Refreshing the Catalogue")
	v.Press("u")
	v.WaitForText("Upgrading demo…")
	close(proceed)
	v.waitForLine("demo 2.0.0 latest")
	v.WaitForText("1 installed, all up to date")
	if n := m.requests.Load() - before; n != 1 {
		t.Errorf("asked for the Shared Catalogue %d times, want once", n)
	}
}

func TestViewKeepsTheSelectedPackageWhenTheCatalogueChanges(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("search", "demo") // gets a local copy
	writeFile(t, filepath.Join(m.recipes, "ademo.toml"), otherRecipe)
	m.release(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	proceed := make(chan struct{})
	m.stall(proceed)
	v := m.view()
	v.Press("/demo")
	v.WaitForText("> demo")
	v.Press(keyEnter)
	v.WaitForText("i install")
	close(proceed)
	v.waitForLine("ademo 1.0.0")
	v.WaitForText("> demo")
	v.Press("i")
	v.WaitForText("Installed demo 1.0.0")
	m.expectListed("demo", "1.0.0")
}

func TestViewUpdatesAPackageReplacedByTheSameVersion(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "override 1.0.0"))
	m.mustPunch("install", "demo")
	m.addPersonal("demo", otherRecipe)
	v := m.view()
	v.waitForLine("demo 1.0.0 latest 1.0.0 available")
	v.Press("u")
	v.WaitForText("Replaced demo 1.0.0 by 1.0.0")
	v.WaitForText("1 installed, all up to date")
	v.waitForLine("demo 1.0.0 latest")
}

func TestViewAsksBeforeRemovingOnATinyScreen(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	v := m.open(t.Context(), 40, 3)
	v.WaitForText("1 installed")
	v.Press("x")
	v.WaitForText("Remove demo?")
}

func TestViewReportsCatalogueWarningsWithAChange(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.register(filepath.Join(t.TempDir(), "missing"))
	said := m.punch("upgrade", "demo")
	if !strings.Contains(said.stderr, "Warning: cannot use your Personal Catalogue") {
		t.Fatalf("punch upgrade said %q", said.stderr)
	}
	v := m.view()
	v.WaitForText("cannot use your Personal Catalogue")
	v.Press("u")
	v.WaitForText("o output")
	v.WaitForNoText("Upgrading demo…")
	v.expectReport(said.stderr)
}
