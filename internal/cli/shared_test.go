package cli_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/githubtest"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

// sharedMachine is a machine with no Catalogue configured, which therefore uses
// the Shared Catalogue. The real publishing job writes the published file.
type sharedMachine struct {
	*machine
	github    *githubtest.Server
	recipes   string // directory of Recipes
	published string // directory of published files
	now       time.Time
	requests  atomic.Int32 // for the published file
	sent      atomic.Int32 // times that its content was sent
	// intercept, if set, answers requests for the published file instead.
	intercept http.HandlerFunc
}

func newSharedMachine(t *testing.T, releases ...githubtest.Release) *sharedMachine {
	t.Helper()
	m := &sharedMachine{
		machine:   newMachine(t),
		github:    githubtest.StartServer(t, releases...),
		published: t.TempDir(),
		now:       time.Date(2026, 12, 26, 12, 0, 0, 0, time.Local),
	}
	m.recipes, m.app.Catalogue = m.app.Catalogue, ""
	server := httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(server.Close)
	m.app.GitHubURL = m.github.URL
	m.app.SharedCatalogueURL = server.URL + "/catalogue.json"
	m.app.Now = func() time.Time { return m.now }
	m.runJob()
	return m
}

// runJob publishes the Shared Catalogue as it now is.
func (m *sharedMachine) runJob() {
	m.t.Helper()
	client := upstream.Client{GitHubURL: m.github.URL, NodeURL: m.app.NodeURL, GoURL: m.app.GoURL,
		AdoptiumURL: m.app.AdoptiumURL, DotnetURL: m.app.DotnetURL, ZigURL: m.app.ZigURL, RustURL: m.app.RustURL, PythonURL: m.app.PythonURL}
	if err := catalogue.Publish(m.t.Context(), client, m.recipes, m.published); err != nil {
		m.t.Fatal(err)
	}
}

// release makes these the Upstream's releases and publishes them.
func (m *sharedMachine) release(releases ...githubtest.Release) {
	m.t.Helper()
	m.github.SetReleases(releases...)
	m.runJob()
}

func (m *sharedMachine) serve(w http.ResponseWriter, req *http.Request) {
	m.requests.Add(1)
	if m.intercept != nil {
		m.intercept(w, req)
		return
	}
	text, err := os.ReadFile(filepath.Join(m.published, "catalogue.json"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	etag := fmt.Sprintf(`W/"%x"`, sha256.Sum256(text))
	w.Header().Set("ETag", etag)
	if req.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	m.sent.Add(1)
	w.Write(text)
}

func TestInstallWorksWithNoCatalogueConfigured(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"), demoRelease("1.2.0"))
	asked := m.github.Requests()
	m.mustPunch("install", "demo")
	m.expectDemoPrints("demo 1.2.0")
	if n := m.github.Requests() - asked; n != 0 {
		t.Errorf("asked the Upstream %d times, want 0", n)
	}
	m.expectFailure([]string{"install", "nosuch"}, `no Recipe for "nosuch"`)
	m.expectFailure([]string{"install", "../demo"}, "not a valid Package name")
}

// expectRequests checks how often the published file was asked for and sent.
func (m *sharedMachine) expectRequests(requests, sent int32) {
	m.t.Helper()
	if r, s := m.requests.Load(), m.sent.Load(); r != requests || s != sent {
		m.t.Errorf("the published file was asked for %d times and sent %d times, want %d and %d", r, s, requests, sent)
	}
}

func TestLocalCopyIsRefreshedOnlyWhenOverAnHourOld(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.expectRequests(1, 1)

	m.release(demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(59 * time.Minute)
	m.mustPunch("upgrade")
	m.expectRequests(1, 1)
	m.expectListed("demo", "1.0.0")

	m.now = m.now.Add(2 * time.Minute)
	m.mustPunch("upgrade")
	m.expectRequests(2, 2)
	m.expectListed("demo", "2.0.0")
}

func TestUnchangedCatalogueIsNotDownloadedAgain(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.now = m.now.Add(61 * time.Minute)
	m.mustPunch("upgrade")
	m.expectRequests(2, 1)

	// Finding it unchanged is good for another hour.
	m.now = m.now.Add(59 * time.Minute)
	m.mustPunch("sync")
	m.expectRequests(2, 1)
}

func TestRefreshIsForcedByTheFlag(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	for i, args := range [][]string{
		{"install", "demo", "--refresh"},
		{"install", "--refresh", "demo"},
		{"upgrade", "--refresh"},
		{"upgrade", "demo", "--refresh"},
		{"sync", "--refresh"},
		{"sync", "--refresh", "--prune"},
	} {
		m.mustPunch(args...)
		m.expectRequests(int32(i+1), 1)
	}
	m.expectFailure([]string{"list", "--refresh"}, "Usage:")
}

func TestClockSetBackDoesNotPreventRefreshes(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.now = m.now.Add(-24 * time.Hour)
	m.mustPunch("upgrade")
	m.expectRequests(2, 1)
}

func TestCheckingAllPackagesTakesOneRequest(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	for _, name := range []string{"other", "third"} {
		writeFile(t, filepath.Join(m.recipes, name+".toml"), otherRecipe+"[commands]\n"+name+" = \""+name+"\"\n")
	}
	m.release(withOther(demoRelease("1.0.0"), "1.0.0"))
	for _, name := range []string{"demo", "other", "third"} {
		m.mustPunch("install", name)
	}
	m.now = m.now.Add(2 * time.Hour)
	before, asked := m.requests.Load(), m.github.Requests()
	r := m.mustPunch("upgrade")
	if want := "demo 1.0.0 is up to date\nother 1.0.0 is up to date\nthird 1.0.0 is up to date\n"; r.stdout != want {
		t.Errorf("printed %q, want %q", r.stdout, want)
	}
	if n := int(m.requests.Load()-before) + m.github.Requests() - asked; n != 1 {
		t.Errorf("checking 3 Packages took %d requests, want 1", n)
	}
}

func TestLocalCopyIsUsedWhenTheDownloadFails(t *testing.T) {
	failures := map[string]http.HandlerFunc{
		"offline":     func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"error":       func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"interrupted": breakOff(func(*http.Request) { panic(http.ErrAbortHandler) }),
		"not JSON":    func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>Log in to the Wi-Fi</html>") },
		"empty":       func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"format":1}`) },
		"new format":  func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"format":2}`) },
		"no checksum": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `{"format":1,"packages":{"demo":{"releases":[{"version":"9.0.0","files":{"macos-arm64":{"name":"demo-mac"}}}]}}}`)
		},
	}
	for name, failure := range failures {
		t.Run(name, func(t *testing.T) {
			m := newSharedMachine(t, demoRelease("1.0.0"))
			m.intercept = failure
			m.expectFailure([]string{"install", "demo"}, "Shared Catalogue", "no local copy")
			m.expectNothingActive()

			m.intercept = nil
			m.mustPunch("upgrade", "--refresh") // nothing is installed yet
			m.mustPunch("install", "demo")
			m.now = m.now.Add(2 * time.Hour)
			m.intercept = failure
			r := m.mustPunch("install", "demo@1")
			if !strings.Contains(r.stderr, "using the local copy") || !strings.Contains(r.stderr, "2026-12-26 12:00") {
				t.Errorf("said %q, want a mention of the local copy and its age", r.stderr)
			}

			// The copy is still intact and still due for a refresh.
			m.intercept = nil
			requests, sent := m.requests.Load(), m.sent.Load()
			m.mustPunch("upgrade")
			m.expectRequests(requests+1, sent)
		})
	}
}

func TestDamagedLocalCopyIsDownloadedAgain(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	writeFile(t, filepath.Join(m.app.Home, "shared-catalogue.json"), "{")
	m.mustPunch("install", "demo")
	m.expectRequests(2, 2)
}

// demoReleases are 21 versions, 3.20.0 to 3.0.0. The published history is one
// shorter and thus leaves out 3.0.0.
func demoReleases() []githubtest.Release {
	var releases []githubtest.Release
	for minor := 20; minor >= 0; minor-- {
		releases = append(releases, demoRelease(fmt.Sprintf("3.%d.0", minor)))
	}
	return releases
}

func TestExactVersionOutsideTheHistoryComesFromTheUpstream(t *testing.T) {
	m := newSharedMachine(t, demoReleases()...)
	r := m.mustPunch("install", "demo@3.0.0")
	if strings.Contains(r.stderr, "Warning") {
		t.Errorf("warned although the checksum is published: %q", r.stderr)
	}
	m.expectDemoPrints("demo 3.0.0")
	m.expectWantedList("[packages]\ndemo = \"3.0.0\"\n")

	m.expectFailure([]string{"install", "demo@9.9.9"}, "demo has no installable release 9.9.9")
	m.expectFailure([]string{"install", "demo@9"}, "demo has no installable release 9.x", "newest is 3.20.0")
}

func TestExactVersionNewerThanTheHistoryIsFound(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.github.SetReleases(demoRelease("1.1.0"), demoRelease("1.0.0")) // the job has not run yet
	m.mustPunch("install", "demo@1.1.0")
	m.expectDemoPrints("demo 1.1.0")
}

func TestSyncInstallsAnExactVersionOutsideTheHistory(t *testing.T) {
	m := newSharedMachine(t, demoReleases()...)
	writeFile(t, m.wantedList(), "[packages]\ndemo = \"3.0.0\"\n")
	m.mustPunch("sync")
	m.expectDemoPrints("demo 3.0.0")
}

func TestPackageStaysWhenItsReleaseLineLeavesTheHistory(t *testing.T) {
	m := newSharedMachine(t, demoRelease("3.0.0"))
	m.mustPunch("install", "demo@3.0")
	m.release(demoReleases()...)
	r := m.mustPunch("upgrade", "--refresh")
	if !strings.Contains(r.stdout, "demo stays at 3.0.0") || !strings.Contains(r.stdout, "3.0.x") {
		t.Errorf("printed %q, want an explanation of why demo stays", r.stdout)
	}
	m.expectListed("demo", "3.0.0")
}

// setOldest replaces the file of 3.0.0, which is outside the history.
func (m *sharedMachine) setOldest(file githubtest.File) {
	file.Name = "demo-mac"
	releases := demoReleases()
	releases[len(releases)-1].Files[0] = file
	m.github.SetReleases(releases...)
}

func TestChecksumThatIsNotPublishedIsRecorded(t *testing.T) {
	m := newSharedMachine(t, demoReleases()...)
	m.setOldest(githubtest.File{Content: script("original"), NoDigest: true})
	r := m.mustPunch("install", "demo@3.0.0")
	if !strings.Contains(r.stderr, "Warning: ") || !strings.Contains(r.stderr, "publishes no") {
		t.Errorf("said %q, want a warning that there is no checksum", r.stderr)
	}
	m.expectDemoPrints("original")
	m.mustPunch("remove", "demo") // the record outlives the Package

	for _, swapped := range []githubtest.File{
		{Content: script("swapped"), NoDigest: true},
		{Content: script("swapped")}, // now with a checksum
	} {
		m.setOldest(swapped)
		m.expectFailure([]string{"install", "demo@3.0.0"}, "checksum", "recorded", "checksums.json")
		m.expectNothingActive()
	}

	m.setOldest(githubtest.File{Content: script("original"), NoDigest: true})
	if r := m.mustPunch("install", "demo@3.0.0"); strings.Contains(r.stderr, "Warning: ") {
		t.Errorf("warned about a file that matches the record: %q", r.stderr)
	}
	m.expectDemoPrints("original")
}

func TestUnreadableChecksumRecordStopsTheInstall(t *testing.T) {
	m := newSharedMachine(t, demoReleases()...)
	writeFile(t, filepath.Join(m.app.Home, "checksums.json"), "{")
	m.expectFailure([]string{"install", "demo@3.0.0"}, "checksums.json")
	m.expectNothingActive()
}

func TestFailedDownloadRecordsNoChecksum(t *testing.T) {
	m := newMachine(t)
	m.publish(githubtest.Release{Tag: "v1.0.0", Files: []githubtest.File{{Name: "demo-mac", NoDigest: true}}})
	m.addRecipe("demo", demoRecipe+"[commands]\ndemo = \"missing\"\n")
	m.expectFailure([]string{"install", "demo"}, "missing")
	m.addRecipe("demo", demoRecipe)
	m.publish(githubtest.Release{Tag: "v1.0.0", Files: []githubtest.File{{Name: "demo-mac", Content: script("good"), NoDigest: true}}})
	m.mustPunch("install", "demo")
	m.expectDemoPrints("good")
}

func TestSearchListsMatchingPackages(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	for _, name := range []string{"other", "another"} {
		writeFile(t, filepath.Join(m.recipes, name+".toml"), otherRecipe)
	}
	m.release(withOther(demoRelease("2.0.0"), ""), demoRelease("1.0.0"))
	for text, want := range map[string]string{
		"other": "another 2.0.0 other 2.0.0",
		"DEM":   "demo 2.0.0",
		"o":     "another 2.0.0 demo 2.0.0 other 2.0.0",
	} {
		r := m.mustPunch("search", text)
		if got := strings.Join(strings.Fields(r.stdout), " "); got != want {
			t.Errorf("punch search %s printed %q, want %q", text, got, want)
		}
	}
	m.expectFailure([]string{"search", "nosuch"}, `no Package matches "nosuch"`)
	m.expectFailure([]string{"search"}, "Usage:")
}

func TestSearchMarksPackagesWithNoBuildForThePlatform(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.app.Platform = recipe.LinuxARM64
	if r := m.mustPunch("search", "demo"); !strings.Contains(r.stdout, "no build for linux-arm64") {
		t.Errorf("printed %q", r.stdout)
	}
}

func TestSearchRefreshesTheLocalCopy(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("search", "demo")
	m.mustPunch("search", "demo")
	m.expectRequests(1, 1)
	m.mustPunch("search", "demo", "--refresh")
	m.expectRequests(2, 1)
	m.now = m.now.Add(2 * time.Hour)
	m.mustPunch("search", "demo")
	m.expectRequests(3, 1)
}

func TestSearchFindsRecipesInACatalogueDirectory(t *testing.T) {
	m := newMachine(t)
	if r := m.mustPunch("search", "dem"); strings.TrimSpace(r.stdout) != "demo" {
		t.Errorf("printed %q, want demo", r.stdout)
	}
	m.app.Catalogue = "/nonexistent/catalogue"
	m.expectFailure([]string{"search", "demo"}, "/nonexistent/catalogue")
}

func TestReleaseLineOutsideTheHistoryComesFromTheUpstream(t *testing.T) {
	m := newSharedMachine(t, demoReleases()...)
	m.github.SetReleases(append(demoReleases(), demoRelease("2.5"), demoRelease("2.5.1"))...)
	writeFile(t, m.wantedList(), "[packages]\ndemo = \"2.5\"\n")
	m.mustPunch("sync")
	m.expectDemoPrints("demo 2.5.1")

	asked := m.github.Requests()
	m.mustPunch("upgrade")
	if n := m.github.Requests() - asked; n != 0 {
		t.Errorf("upgrade asked the Upstream %d times, want 0", n)
	}
}

func TestSkippedVersionWhoseReleaseLineLeftTheHistoryStaysSkipped(t *testing.T) {
	m := newSharedMachine(t, demoRelease("3.0.0"), demoRelease("2.0.0"))
	m.mustPunch("install", "demo@2.0.0")
	m.mustPunch("install", "demo@3.0")
	m.mustPunch("rollback", "demo")
	m.release(demoReleases()...)
	asked := m.github.Requests()
	r := m.mustPunch("upgrade", "--refresh")
	if !strings.Contains(r.stdout, "demo stays at 2.0.0: you rolled back from 3.0.0") {
		t.Errorf("printed %q", r.stdout)
	}
	if n := m.github.Requests() - asked; n != 0 {
		t.Errorf("upgrade asked the Upstream %d times, want 0", n)
	}
}

func TestSwappedFileIsRejectedAfterItsVersionLeftTheHistory(t *testing.T) {
	original := demoRelease("3.0.0")
	original.Files[0].NoDigest = true // so the job computes the checksum
	m := newSharedMachine(t, original)
	m.mustPunch("install", "demo@3.0.0")
	m.release(demoReleases()...)

	// The file on disk is known to be good, so there is nothing to download.
	m.setOldest(githubtest.File{Content: script("swapped"), NoDigest: true})
	if r := m.mustPunch("install", "demo@3.0.0", "--refresh"); strings.Contains(r.stderr, "Warning") {
		t.Errorf("said %q, want no warning", r.stderr)
	}
	m.expectDemoPrints("demo 3.0.0")

	m.mustPunch("remove", "demo")
	m.expectFailure([]string{"install", "demo@3.0.0"}, "checksum mismatch", "recorded")
	m.expectNothingActive()
}

func TestNewPublishedChecksumReplacesAnEarlierPublishedOne(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.publish(githubtest.Release{Tag: "v1.0.0", Files: []githubtest.File{{Name: "demo-mac", Content: script("rebuilt")}}})
	m.mustPunch("install", "demo")
	m.expectDemoPrints("rebuilt")
}

func TestSearchShowsTheVersionThatInstallWouldPick(t *testing.T) {
	other := githubtest.Release{Tag: "v2.0.0", Files: []githubtest.File{{Name: "demo-linux", Content: script("linux")}}}
	m := newSharedMachine(t, other, demoRelease("1.0.0"))
	if r := m.mustPunch("search", "demo"); !strings.Contains(r.stdout, "2.0.0 has no build for macos-arm64") {
		t.Errorf("printed %q", r.stdout)
	}
	m.expectFailure([]string{"install", "demo"}, "demo 2.0.0 has no build for macos-arm64")
}

func TestSearchInACatalogueDirectoryKeepsTheOrderOfItsFiles(t *testing.T) {
	m := newMachine(t)
	writeFile(t, filepath.Join(m.app.Catalogue, "demo-extra.toml"), demoRecipe)
	if got := strings.Fields(m.mustPunch("search", "demo").stdout); strings.Join(got, " ") != "demo-extra demo" {
		t.Errorf("printed %v", got)
	}
}
