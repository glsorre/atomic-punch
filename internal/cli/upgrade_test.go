package cli_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/githubtest"
)

func TestUpgradeMovesToTheNewestVersionWithinTheTrack(t *testing.T) {
	tests := map[string]string{ // the version after the upgrade
		"demo":       "3.0.0",
		"demo@1":     "1.10.0",
		"demo@1.0":   "1.0.1",
		"demo@1.0.0": "1.0.0",
	}
	for argument, want := range tests {
		for _, upgrade := range [][]string{{"upgrade"}, {"upgrade", "demo"}} {
			t.Run(argument, func(t *testing.T) {
				m := newMachine(t)
				m.publish(demoRelease("1.0.0"))
				m.mustPunch("install", argument)
				m.publish(demoRelease("1.0.0"), demoRelease("1.0.1"), demoRelease("1.9.0"),
					demoRelease("1.10.0"), demoRelease("3.0.0"))
				list := readFile(t, m.wantedList())

				r := m.mustPunch(upgrade...)
				wantOutput := "Upgraded demo from 1.0.0 to " + want + "\n"
				if want == "1.0.0" {
					wantOutput = "demo 1.0.0 is up to date\n"
				}
				if r.stdout != wantOutput {
					t.Errorf("printed %q, want %q", r.stdout, wantOutput)
				}
				m.expectDemoPrints("demo " + want)
				m.expectListed("demo", want)
				m.expectWantedList(list)
			})
		}
	}
}

// withOther adds a build of a second Package, "other", to a demo release.
func withOther(r githubtest.Release, prints string) githubtest.Release {
	r.Files = append(r.Files, githubtest.File{Name: "other-mac", Content: script(prints)})
	return r
}

const otherRecipe = `
[github]
repo = "acme/demo"
tag = "v{version}"

[files]
macos-arm64 = "other-mac"
`

func TestOneFailedUpgradeDoesNotStopTheOthers(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.addRecipe("third", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	for _, name := range []string{"demo", "other", "third"} {
		m.mustPunch("install", name)
	}
	m.addRecipe("third", "[github")
	m.publish(withOther(badChecksum(demoRelease("2.0.0")), "other 2.0.0"))

	r := m.punch("upgrade")
	if r.code != 1 {
		t.Errorf("exited with %d, want 1", r.code)
	}
	if want := "Upgraded other from 1.0.0 to 2.0.0\n"; r.stdout != want {
		t.Errorf("printed %q, want %q", r.stdout, want)
	}
	for _, want := range []string{"cannot upgrade demo", "checksum", "cannot upgrade third", "third.toml", "2 of 3 Packages"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("said %q, want a mention of %q", r.stderr, want)
		}
	}
	m.expectDemoPrints("demo 1.0.0")
	m.expectPrints("other", "other 2.0.0")
	m.expectListed("demo", "1.0.0", "other", "2.0.0", "third", "1.0.0")
}

func TestUpgradingOnePackageLeavesOthers(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	m.publish(withOther(demoRelease("2.0.0"), "other 2.0.0"))
	m.mustPunch("upgrade", "demo")
	m.expectListed("demo", "2.0.0", "other", "1.0.0")
}

func TestUpgradeKeepsExactlyOnePrevious(t *testing.T) {
	m := newMachine(t)
	for _, step := range []struct {
		version string
		onDisk  []string
	}{
		{"1.0.0", []string{"1.0.0"}},
		{"1.1.0", []string{"1.0.0", "1.1.0"}},
		{"1.2.0", []string{"1.1.0", "1.2.0"}},
	} {
		m.publish(demoRelease(step.version))
		if step.version == "1.0.0" {
			m.mustPunch("install", "demo")
		}
		// The second one is up to date, and must not touch the previous version.
		for range 2 {
			m.mustPunch("upgrade")
			m.expectDemoPrints("demo " + step.version)
			m.expectVersionsOnDisk(step.onDisk...)
		}
	}
}

func TestPackageThatIsUpToDateIsNotDownloadedAgain(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	r := m.mustPunch("upgrade")
	if r.stdout != "demo 1.0.0 is up to date\n" || r.stderr != "" {
		t.Errorf("printed %q and %q", r.stdout, r.stderr)
	}
}

func TestExactVersionIsUpToDateWithoutAskingTheUpstream(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo@1.0.0")
	m.publish() // even if its Upstream withdraws it
	if r := m.mustPunch("upgrade"); r.stdout != "demo 1.0.0 is up to date\n" {
		t.Errorf("printed %q", r.stdout)
	}
	m.expectDemoPrints("demo 1.0.0")
}

func TestUpgradeDoesNotGoBackWhenTheUpstreamWithdrawsAVersion(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.9.0"), demoRelease("1.10.0"))
	m.mustPunch("install", "demo")
	m.publish(demoRelease("1.9.0"))
	if r := m.mustPunch("upgrade"); r.stdout != "demo 1.10.0 is up to date\n" {
		t.Errorf("printed %q", r.stdout)
	}
	m.expectDemoPrints("demo 1.10.0")
}

func TestUpgradeFollowsATrackEditedByHand(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"), demoRelease("1.1.0"), demoRelease("2.0.0"))
	m.mustPunch("install", "demo")
	writeFile(t, m.wantedList(), "[packages]\ndemo = \"1\"\n")
	m.mustPunch("upgrade")
	m.expectDemoPrints("demo 1.1.0")
	m.expectVersionsOnDisk("1.1.0", "2.0.0")
}

func TestPackageWithNoUsableTrackIsNotUpgraded(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.publish(demoRelease("2.0.0"))
	for list, message := range map[string]string{
		"[packages]\n":                "not on the Wanted List",
		"[packages]\ndemo = 1\n":      "must be a string",
		"[packages]\ndemo = \"v1\"\n": "not a version",
		"[packages\n":                 "invalid Wanted List",
	} {
		writeFile(t, m.wantedList(), list)
		m.expectFailure([]string{"upgrade"}, "cannot upgrade demo", message, m.wantedList())
		m.expectDemoPrints("demo 1.0.0")
		m.expectWantedList(list)
	}
}

func TestUpgradingAPackageThatIsNotInstalledFailsClearly(t *testing.T) {
	m := newMachine(t)
	m.expectFailure([]string{"upgrade", "demo"}, "demo is not installed")
	m.expectFailure([]string{"upgrade", "demo@2"}, "not a valid Package name")
	m.mustPunch("upgrade") // nothing to do
}

func TestInterruptedUpgradeKeepsTheActiveVersionAndStops(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m.publishServing("2.0.0", "", breakOff(func(req *http.Request) {
		cancel()
		<-req.Context().Done()
	}))
	var stderr bytes.Buffer
	m.app.Stdout, m.app.Stderr = io.Discard, &stderr
	if code := m.app.Run(ctx, []string{"upgrade"}); code != 1 {
		t.Errorf("exited with %d, want 1", code)
	}
	if strings.Contains(stderr.String(), "cannot upgrade other") {
		t.Errorf("went on after the interrupt: %q", stderr.String())
	}
	m.expectDemoPrints("demo 1.0.0")
	m.expectVersionsOnDisk("1.0.0")

	m.publish(withOther(demoRelease("2.0.0"), "other 2.0.0"))
	m.mustPunch("upgrade")
	m.expectListed("demo", "2.0.0", "other", "2.0.0")
}

func TestTrackEditedDuringTheDownloadIsRespected(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	const edited = "[packages]\ndemo = \"1\"\n"
	content := script("demo 2.0.0")
	m.publishServing("2.0.0", content, func(w http.ResponseWriter, _ *http.Request) {
		writeFile(t, m.wantedList(), edited)
		fmt.Fprint(w, content)
	})
	m.expectFailure([]string{"upgrade", "demo"}, "cannot upgrade demo", "changed meanwhile")
	m.expectDemoPrints("demo 1.0.0")
	m.expectVersionsOnDisk("1.0.0")
	m.expectWantedList(edited)
}

func TestPackageRemovedWhileAskingTheUpstreamStaysRemoved(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.publish(demoRelease("2.0.0"))
	github := m.app.GitHubURL
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		m.mustPunch("remove", "demo")
		http.Redirect(w, req, github+req.URL.RequestURI(), http.StatusFound)
	}))
	defer server.Close()
	m.app.GitHubURL = server.URL
	m.expectFailure([]string{"upgrade", "demo"}, "cannot upgrade demo", "changed meanwhile")
	m.expectNothingActive()
	m.expectWantedList("[packages]\n")
}

func TestPackageIsUpToDateEvenIfItsFileCanNoLongerBeInstalled(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	unverifiable := demoRelease("1.0.0")
	unverifiable.Files[0].NoDigest = true
	m.publish(unverifiable)
	if r := m.mustPunch("upgrade"); r.stdout != "demo 1.0.0 is up to date\n" {
		t.Errorf("printed %q", r.stdout)
	}
}

func TestUpgradeFinishesASwitchThatWasKilled(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", bundledRecipe)
	var releases []githubtest.Release
	for _, version := range []string{"1.0.0", "1.1.0", "1.2.0"} {
		releases = append(releases, archiveRelease(version, ".tar.gz", tarball(t, bundledEntries(version)...)))
		m.publish(releases...)
		m.mustPunch("install", "demo")
	}
	// As if punch had been killed just after it made 1.2.0 active.
	packageDir := filepath.Join(m.app.Home, "packages", "demo")
	writeFile(t, filepath.Join(packageDir, "1.0.0", "demo"), "")
	if err := os.Symlink("1.1.0", filepath.Join(packageDir, "unfinished")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(m.app.Home, "share")); err != nil {
		t.Fatal(err)
	}

	if r := m.mustPunch("upgrade"); r.stdout != "demo 1.2.0 is up to date\n" {
		t.Errorf("printed %q", r.stdout)
	}
	m.expectVersionsOnDisk("1.1.0", "1.2.0")
	if _, err := os.Stat(m.share(manPage)); err != nil {
		t.Errorf("the man page is not linked: %v", err)
	}
}
