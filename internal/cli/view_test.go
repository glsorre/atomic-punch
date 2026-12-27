package cli_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/ttytest"
)

// These tests run punch with no arguments on a pseudo-terminal, press keys and
// look at the screen.

const (
	keyDown   = "\x1b[B"
	keyHome   = "\x1b[H"
	keyEnd    = "\x1b[F"
	keyEscape = "\x1b"
	keyEnter  = "\r"
	keyCtrlC  = "\x03"
)

// view is a running full-screen view.
type view struct {
	*ttytest.Terminal
	t      *testing.T
	stderr bytes.Buffer
	exited chan int
}

// open runs punch with no arguments on a terminal of the given size.
func (m *machine) open(ctx context.Context, columns, rows int) *view {
	m.t.Helper()
	v := &view{Terminal: ttytest.Open(m.t, columns, rows), t: m.t, exited: make(chan int, 1)}
	app := m.app
	app.Stdin, app.Stdout, app.Stderr = v.Program, v.Program, &v.stderr
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		v.exited <- app.Run(ctx, nil)
	}()
	m.t.Cleanup(func() {
		cancel()
		<-done
	})
	return v
}

func (m *machine) view() *view {
	m.t.Helper()
	return m.open(m.t.Context(), 100, 24)
}

// line returns the line of the screen that starts with name, but for the mark of
// the selected one, with single spaces.
func (v *view) line(name string) string {
	for line := range strings.Lines(v.Text()) {
		fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), ">"))
		if len(fields) > 0 && fields[0] == name {
			return strings.Join(fields, " ")
		}
	}
	return ""
}

// waitForLine waits for a line of just these words.
func (v *view) waitForLine(line string) {
	v.t.Helper()
	name, _, _ := strings.Cut(line, " ")
	v.WaitFor("the line "+line, func() bool { return v.line(name) == line })
}

// waitForExit waits until punch has exited and restored the screen.
func (v *view) waitForExit(wantCode int) {
	v.t.Helper()
	select {
	case code := <-v.exited:
		if code != wantCode {
			v.t.Errorf("punch exited with %d, want %d: %s", code, wantCode, v.stderr.String())
		}
	case <-time.After(10 * time.Second):
		v.t.Fatalf("punch does not exit:\n%s", v.Text())
	}
	v.WaitForNormalScreen()
}

func TestViewListsInstalledPackagesWithVersionAndTrack(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"), demoRelease("1.2.0"))
	m.mustPunch("install", "demo@1.0")
	v := m.view()
	v.waitForLine("demo 1.0.0 1.0.x")
	if !v.IsFullScreen() {
		t.Error("the view does not use the full screen")
	}
	v.Press("q")
	v.waitForExit(0)
}

func TestViewMarksThePackagesThatUpgradeWouldChange(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	v := m.view()
	v.WaitForText("2 installed, all up to date")
	v.waitForLine("demo 1.0.0 latest")
	v.waitForLine("other 1.0.0 latest")
	v.Press("q")
	v.waitForExit(0)

	m.release(withOther(demoRelease("2.0.0"), "other 2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	v = m.view()
	v.waitForLine("demo 1.0.0 latest 2.0.0 available")
	v.waitForLine("other 1.0.0 latest 2.0.0 available")
	v.WaitForText("2 installed, 2 outdated")
}

func TestViewDoesNotMarkWhatUpgradeWouldKeep(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.release(demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.mustPunch("upgrade", "--refresh")
	m.mustPunch("rollback", "demo")
	v := m.view()
	v.WaitForText("1 installed, all up to date")
	v.waitForLine("demo 1.0.0 latest")
	v.WaitForText("you rolled back from 2.0.0")
	v.Press("q")
	v.waitForExit(0)

	m.mustPunch("install", "demo@1")
	v = m.view()
	v.WaitForText("1 installed, all up to date")
	v.waitForLine("demo 1.0.0 1.x")
}

func TestViewSaysWhichPackagesItCannotCheck(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	m.github.SetReleases()
	v := m.view()
	v.waitForLine("other 1.0.0 latest cannot check")
	v.WaitForText("2 installed, 0 outdated, 1 unknown")
	v.Press(keyDown) // to other
	v.WaitForText("cannot upgrade other: other has no installable release")
}

func TestViewSearchesTheCatalogues(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.addPersonal("quiet", otherRecipe)
	m.mustPunch("install", "demo")
	m.release(demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	v := m.view()
	v.WaitForText("1 outdated")

	v.Press("/") // lists all that is available
	v.waitForLine("demo 2.0.0 installed 1.0.0")
	v.waitForLine("other in the Personal Catalogue")
	v.waitForLine("quiet in the Personal Catalogue")

	v.Press("Qu") // q does not quit here
	v.WaitForNoText("demo")
	v.WaitForNoText("other")
	v.waitForLine("quiet in the Personal Catalogue")

	v.Press("x")
	v.WaitForText(`no Package matches "Qux"`)
	v.Press("\x7f\x7f\x7fDEM")
	v.waitForLine("demo 2.0.0 installed 1.0.0")
	v.WaitForNoText("quiet")

	v.Press(keyEscape) // back to what is installed
	v.waitForLine("demo 1.0.0 latest 2.0.0 available")

	v.Press("/oth" + keyEnter + "q") // enter ends typing, so that q quits
	v.waitForExit(0)
}

func TestViewScrollsThroughALongList(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, demoRelease("1.0.0"))
	for i := range 40 {
		m.addPersonal(fmt.Sprintf("other%02d", i), otherRecipe)
	}
	v := m.open(t.Context(), 60, 12)
	v.Press("/other")
	v.WaitForText("other00")
	if strings.Contains(v.Text(), "other39") {
		t.Errorf("the whole list fits, so this tests nothing:\n%s", v.Text())
	}
	v.Press(strings.Repeat(keyDown, 39))
	v.WaitForText("> other39")
	v.WaitForNoText("other00")
	v.WaitForText("Search: other") // the rest of the view stays
	v.Press("x")
	v.WaitForText("no Package matches")
}

// Keys must not queue up, however many Packages the Shared Catalogue has. The limit
// is how long WaitForText waits, which is far more than the view needs.
func TestViewKeepsUpWithAHeldKeyInTheSharedCatalogue(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	text := readFile(t, filepath.Join(m.recipes, "demo.toml"))
	for i := range 100 {
		writeFile(t, filepath.Join(m.recipes, fmt.Sprintf("other%02d.toml", i)), text)
	}
	m.runJob()
	v := m.open(t.Context(), 120, 50)
	v.Press("/other")
	v.WaitForText("1 of 100")
	v.Press(strings.Repeat(keyDown, 99))
	v.WaitForText("100 of 100")
	v.waitForLine("other99 1.0.0")
}

func TestViewIsUsableWhileTheCatalogueRefreshes(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.release(demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	proceed := make(chan struct{})
	m.stall(proceed)

	v := m.view()
	v.waitForLine("demo 1.0.0 latest")
	v.WaitForText("Refreshing the Catalogue")
	v.Press("/de")
	v.waitForLine("demo 1.0.0 installed 1.0.0") // as in the local copy
	close(proceed)
	v.waitForLine("demo 2.0.0 installed 1.0.0")
	v.WaitForNoText("Refreshing")
	v.Press(keyEscape)
	v.WaitForText("1 outdated")
}

// stall delays the answers to requests for the published file.
func (m *sharedMachine) stall(proceed <-chan struct{}) {
	m.intercept = func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-proceed:
			http.ServeFile(w, req, filepath.Join(m.published, "catalogue.json"))
		case <-req.Context().Done():
		}
	}
}

func TestViewCanBeQuitWhileTheCatalogueRefreshes(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.stall(nil)
	v := m.view()
	v.WaitForText("Refreshing the Catalogue")
	v.Press("/de" + keyCtrlC)
	v.waitForExit(0)
}

func TestViewShowsWhenItIsOffline(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	online := m.view()
	online.WaitForText("all up to date")
	online.WaitForNoText("Offline")

	m.intercept = func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
	m.now = m.now.Add(2 * time.Hour)
	v := m.view()
	v.WaitForText("Offline")
	v.WaitForText("using the local copy from 2026-12-26 12:00")
	v.WaitForText("1 installed, all up to date")
	v.Press("/")
	v.waitForLine("demo 1.0.0 installed 1.0.0")
}

func TestViewShowsWhenItIsOfflineWithoutALocalCopy(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.intercept = func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
	v := m.view()
	v.WaitForText("Offline")
	v.WaitForText("there is no local copy yet")
	v.Press("q")
	v.waitForExit(0)
}

func TestViewShowsWhenThePersonalCatalogueIsOffline(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, demoRelease("1.0.0"))
	m.register("file://" + filepath.Join(t.TempDir(), "missing.git"))
	v := m.view()
	v.WaitForText("Offline")
	v.WaitForText("cannot use your Personal Catalogue")
	v.Press("/")
	v.waitForLine("demo 1.0.0")
}

func TestViewRestoresTheScreenWhenInterrupted(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.stall(nil)
	ctx, interrupt := context.WithCancel(t.Context())
	v := m.open(ctx, 100, 24)
	v.WaitForText("Refreshing the Catalogue")
	interrupt()
	v.waitForExit(1)
	if got := v.stderr.String(); got != "punch: interrupted\n" {
		t.Errorf("said %q", got)
	}
}

func TestViewRestoresTheScreenWhenItCrashes(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	shown := make(chan struct{})
	m.app.Now = func() time.Time {
		<-shown
		panic("the clock is broken")
	}
	v := m.view()
	v.WaitForText("Nothing is installed")
	close(shown)
	v.waitForExit(1)
	if got := v.stderr.String(); !strings.Contains(got, "the clock is broken") {
		t.Errorf("said %q, want the reason", got)
	}
}

func TestViewDoesNotOfferAVersionWithoutABuildForThisPlatform(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	elsewhere := demoRelease("2.0.0")
	elsewhere.Files[0].Name = "demo-linux"
	m.release(elsewhere, demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	v := m.view()
	v.WaitForText("1 installed, all up to date")
	v.waitForLine("demo 1.0.0 latest")
	v.WaitForText("demo stays at 1.0.0: 2.0.0 has no build for macos-arm64")
}

func TestViewShowsWhenOnlyTheUpstreamIsOutOfReach(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "other")
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	m.app.GitHubURL = server.URL
	v := m.view()
	v.waitForLine("other 1.0.0 latest cannot check")
	v.WaitForText("Offline")
}

func TestViewKeepsWhatMattersOnANarrowScreen(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.release(demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	v := m.open(t.Context(), 48, 12)
	v.waitForLine("demo 1.0.0 latest 2.0.0 available")
	v.WaitForText("u upgrade   x remove   q quit")
	v.Press("q")
	v.waitForExit(0)

	v = m.open(t.Context(), 40, 12)
	v.waitForLine("demo 1.0.0 2.0.0 available") // without the Track
	v.WaitForText("q quit")
}

func TestViewKeepsItsHelpAtTheBottom(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	v := m.view()
	isLast := func(help string) func() bool {
		return func() bool {
			lines := strings.Split(v.Text(), "\n")
			return len(lines) == 24 && strings.Contains(lines[23], help)
		}
	}
	v.WaitForText("Press / to search the Catalogues")
	v.WaitFor("the help on the last line", isLast("q quit"))
	v.Press("/")
	v.waitForLine("demo 1.0.0")
	v.WaitFor("the help on the last line", isLast("enter done"))
}

func TestViewShowsWhereInALongListTheUserIs(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, demoRelease("1.0.0"))
	for i := range 40 {
		m.addPersonal(fmt.Sprintf("other%02d", i), otherRecipe)
	}
	v := m.open(t.Context(), 60, 12)
	v.Press("/other")
	v.WaitForText("1 of 40")
	v.Press(keyEnd)
	v.WaitForText("40 of 40")
	v.WaitForText("> other39")
	v.Press(keyHome + keyEnter + "jjk")
	v.WaitForText("> other01")
	v.WaitForText("2 of 40")
}
