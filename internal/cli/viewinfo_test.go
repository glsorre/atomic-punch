package cli_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// expectDetails waits until the view shows each of the lines, which punch info
// printed.
func (v *view) expectDetails(printed string) {
	v.t.Helper()
	for line := range strings.Lines(printed) {
		v.WaitForText(strings.TrimSpace(line))
	}
}

// startServer runs a web server and returns its URL.
func startServer(t *testing.T, serve http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(serve)
	t.Cleanup(server.Close)
	return server.URL
}

func TestViewShowsTheDetailsThatInfoPrints(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.release(demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.mustPunch("upgrade", "--refresh")
	m.release(demoRelease("3.0.0"), demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	printed := m.mustPunch("info", "demo").stdout
	v := m.view()
	v.WaitForText("enter details")
	v.Press(keyEnter)
	v.WaitForText("esc close")
	v.expectDetails(printed)
	v.WaitForText("Upgrade:    to 3.0.0")

	v.Press("uxr") // the details are only to read
	v.Press(keyEscape)
	v.waitForLine("demo 2.0.0 latest 3.0.0 available")
	m.expectListed("demo", "2.0.0")
	v.Press(keyEnter)
	v.WaitForText("esc close")
	v.Press("q")
	v.waitForExit(0)
}

func TestViewShowsTheDetailsOfASearchResult(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	v := m.view()
	v.Press("/de")
	v.waitForLine("demo 1.0.0")
	v.Press(keyEnter) // ends the typing
	v.WaitForText("i install")
	v.Press(keyEnter)
	v.WaitForText("Upstream:  github.com/acme/demo")
	v.WaitForNoText("Installed:")
	v.Press(keyEscape)
	v.WaitForText("i install")
	v.waitForLine("demo 1.0.0")
}

func TestViewShowsDetailsWhileItAsksTheUpstream(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	answer := make(chan struct{})
	github := m.app.GitHubURL
	m.app.GitHubURL = startServer(t, func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-answer:
		case <-req.Context().Done():
		}
		http.Redirect(w, req, github+req.URL.RequestURI(), http.StatusFound)
	})
	v := m.view()
	v.WaitForText("Nothing is installed")
	v.Press("/other")
	v.waitForLine("other in the Personal Catalogue")
	v.Press(keyEnter + keyEnter)
	v.WaitForText("Newest:    checking…")
	v.WaitForText("Commands:  other")
	close(answer)
	v.WaitForText("Newest:    1.0.0")

	before := m.github.Requests()
	v.Press(keyEscape)
	v.WaitForText("i install")
	v.Press(keyEnter)
	v.WaitForText("Newest:    1.0.0")
	if n := m.github.Requests() - before; n != 0 {
		t.Errorf("asked the Upstream again %d times", n)
	}
}

func TestViewUpdatesTheDetailsAfterAChange(t *testing.T) {
	t.Parallel()
	m := newMachine(t)
	content := demoRelease("1.0.0").Files[0].Content
	proceed := make(chan struct{})
	m.publishServing("1.0.0", content, func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-proceed:
			fmt.Fprint(w, content)
		case <-req.Context().Done():
		}
	})
	v := m.view()
	v.WaitForText("Nothing is installed")
	v.Press("/demo" + keyEnter)
	v.WaitForText("i install")
	v.Press("i" + keyEnter)
	v.WaitForText("esc close")
	v.WaitForNoText("Installed:")
	close(proceed)
	v.WaitForText("Installed:  1.0.0")
}

func TestViewShowsDetailsWithoutACatalogue(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	if err := os.Remove(filepath.Join(m.app.Home, "shared-catalogue.json")); err != nil {
		t.Fatal(err)
	}
	m.app.SharedCatalogueURL = unreachable
	v := m.view()
	v.WaitForText("there is no local copy yet")
	v.Press(keyEnter)
	v.WaitForText("Installed:  1.0.0")
	v.WaitForText("there is no local copy yet")
}

func TestViewWrapsAndScrollsDetailsOnASmallScreen(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.describe(map[string]string{"demo": "Show how it works in quite a few words"})
	m.mustPunch("install", "demo")
	v := m.open(t.Context(), 40, 9)
	v.waitForLine("demo 1.0.0 latest")
	v.Press(keyEnter)
	v.WaitForText("Upstream:")
	v.WaitForNoText("Track:")
	v.Press(keyEnd)
	v.WaitForText("Track:")
}

func TestViewRollsBackOnceConfirmed(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.release(demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.mustPunch("upgrade", "--refresh")
	v := m.view()
	v.WaitForText("r roll back")
	v.Press("r")
	v.WaitForText("Roll back demo from 2.0.0 to 1.0.0?   y roll back   any other key keep")
	v.Press("r")
	v.WaitForNoText("Roll back demo")
	m.expectListed("demo", "2.0.0")

	v.Press("ry")
	v.waitForLine("demo 1.0.0 latest")
	v.WaitForText("Rolled back demo from 2.0.0 to 1.0.0")
	v.WaitForText("you rolled back from 2.0.0")
	v.WaitForNoText("r roll back") // there is no other version left
	v.Press("r")
	v.Press(keyEnter)
	v.WaitForText("Skipped:    2.0.0")
	m.expectDemoPrints("demo 1.0.0")
}

func TestViewAsksBeforeARollbackOnANarrowScreen(t *testing.T) {
	t.Parallel()
	m := newMachine(t)
	m.installThenUpgrade()
	v := m.open(t.Context(), 50, 12)
	v.waitForLine("demo 2.0.0 latest")
	v.Press("r")
	v.WaitForText("Roll back demo?   y roll back")
	v.Press("n")
	v.WaitForNoText("Roll back demo?")
}

func TestViewNoticesInItsDetailsWhatAnotherPunchChanged(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.mustPunch("install", "demo@1")
	v := m.view()
	v.WaitForText("all up to date")
	m.mustPunch("install", "demo@2.0")
	v.Press(keyEnter)
	v.WaitForText("Installed:  2.0.0")
	v.WaitForNoText("checking…")
	v.Press(keyEscape)
	v.waitForLine("demo 2.0.0 2.0.x")
}

func TestViewAsksAgainForANewestVersionItCouldNotGet(t *testing.T) {
	t.Parallel()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "other")
	m.github.SetReleases(withOther(demoRelease("2.0.0"), "other 2.0.0"))
	var isDown atomic.Bool
	github := m.app.GitHubURL
	m.app.GitHubURL = startServer(t, func(w http.ResponseWriter, req *http.Request) {
		if isDown.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		http.Redirect(w, req, github+req.URL.RequestURI(), http.StatusFound)
	})
	v := m.view()
	v.waitForLine("other 1.0.0 latest 2.0.0 available")
	isDown.Store(true)
	v.Press(keyEnter)
	v.WaitForText("Newest:     not known")
	v.WaitForText("Upgrade:    to 2.0.0") // as the list says

	isDown.Store(false)
	v.Press(keyEscape)
	v.WaitForText("2.0.0 available")
	v.Press(keyEnter)
	v.WaitForText("Newest:     2.0.0")
}
