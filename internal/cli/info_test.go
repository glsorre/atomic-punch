package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/githubtest"
	"github.com/glsorre/atomic-punch/internal/recipe"
)

// expectInfo checks what punch info prints of a Package, and all that it says besides.
func (m *machine) expectInfo(name, want string, said ...string) {
	m.t.Helper()
	r := m.mustPunch("info", name)
	if want = strings.TrimPrefix(want, "\n"); r.stdout != want {
		m.t.Errorf("printed\n%s\nwant\n%s", r.stdout, want)
	}
	expectSaid(m.t, r, said...)
	if len(said) == 0 && r.stderr != "" {
		m.t.Errorf("said %q, want nothing", r.stderr)
	}
}

func TestInfoOnAPackageThatIsNotInstalled(t *testing.T) {
	m := newSharedMachine(t, demoRelease("2.0.0"), demoRelease("1.0.0"))
	writeFile(t, filepath.Join(m.recipes, "demo.toml"), demoRecipe+"\n[commands]\nzap = \"demo\"\ndemo = \"demo\"\n")
	m.describe(map[string]string{"demo": "Show how it works"})
	m.expectInfo("demo", `
demo
Description:  Show how it works
Upstream:     github.com/acme/demo
Recipe:       Shared Catalogue
Newest:       2.0.0
Commands:     demo, zap
`)
}

func TestInfoOnAnInstalledPackageAgreesWithUpgradeAndRollback(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo@1")
	m.release(demoRelease("1.1.0"), demoRelease("1.0.0"))
	m.mustPunch("upgrade", "--refresh")
	m.release(demoRelease("2.0.0"), demoRelease("1.2.0"), demoRelease("1.1.0"), demoRelease("1.0.0"))
	list := readFile(t, m.wantedList())
	m.now = m.now.Add(2 * time.Hour)
	m.expectInfo("demo", `
demo
Upstream:   github.com/acme/demo
Recipe:     Shared Catalogue
Newest:     2.0.0
Commands:   demo
Installed:  1.1.0
Track:      1.x
Upgrade:    to 1.2.0
Rollback:   to 1.0.0
`)
	m.expectVersionsOnDisk("1.0.0", "1.1.0")
	m.expectWantedList(list)

	m.mustPunch("rollback", "demo")
	m.expectInfo("demo", `
demo
Upstream:   github.com/acme/demo
Recipe:     Shared Catalogue
Newest:     2.0.0
Commands:   demo
Installed:  1.0.0
Track:      1.x
Upgrade:    to 1.2.0
Skipped:    1.1.0, since you rolled back from it
`)
}

func TestInfoRefreshesTheCatalogueOnRequest(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("info", "demo")
	m.release(demoRelease("2.0.0"))
	if r := m.mustPunch("info", "demo"); !strings.Contains(r.stdout, "1.0.0") {
		t.Errorf("printed %q, but the local copy is recent", r.stdout)
	}
	if r := m.mustPunch("info", "demo", "--refresh"); !strings.Contains(r.stdout, "2.0.0") {
		t.Errorf("printed %q", r.stdout)
	}
}

func TestInfoOnPersonalPackagesAsksTheUpstreamOnce(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "other")
	m.github.SetReleases(withOther(demoRelease("2.0.0"), "other 2.0.0"))
	before := m.github.Requests()
	m.expectInfo("other", `
other
Upstream:   github.com/acme/demo
Recipe:     Personal Catalogue
Newest:     2.0.0
Commands:   other
Installed:  1.0.0
Track:      latest
Upgrade:    to 2.0.0
`)
	if n := m.github.Requests() - before; n != 1 {
		t.Errorf("sent %d requests to the Upstream, want 1", n)
	}
}

func TestInfoSaysWhereAReplacedPackageIsFrom(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("1.0.0"), forkRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.addPersonal("demo", forkRecipe)
	m.expectInfo("demo", `
demo
Upstream:   github.com/me/fork
Recipe:     Override in the Personal Catalogue
Newest:     1.0.0
Commands:   demo
Installed:  1.0.0, from the Shared Catalogue
Track:      latest
Upgrade:    to 1.0.0 from your Personal Catalogue
`)
	m.mustPunch("upgrade")
	if err := os.Remove(filepath.Join(m.personal, "demo.toml")); err != nil {
		t.Fatal(err)
	}
	m.expectInfo("demo", `
demo
Upstream:   github.com/acme/demo
Recipe:     Shared Catalogue
Newest:     1.0.0
Commands:   demo
Installed:  1.0.0, from github.com/me/fork in your Personal Catalogue
Track:      latest
Upgrade:    to 1.0.0 from the Shared Catalogue
`)
}

const unreachable = "http://127.0.0.1:1"

func TestInfoWorksOffline(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	m.app.GitHubURL, m.app.SharedCatalogueURL = unreachable, unreachable
	m.now = m.now.Add(2 * time.Hour)
	m.expectInfo("demo", `
demo
Upstream:   github.com/acme/demo
Recipe:     Shared Catalogue
Newest:     1.0.0
Commands:   demo
Installed:  1.0.0
Track:      latest
`, "using the local copy")
	r := m.mustPunch("info", "other")
	if want := "Newest:     not known\n"; !strings.Contains(r.stdout, want) || strings.Contains(r.stdout, "Upgrade") {
		t.Errorf("printed %q, want %q and nothing on an upgrade", r.stdout, want)
	}
	if n := strings.Count(r.stderr, "asking GitHub"); n != 1 {
		t.Errorf("said %d times that the Upstream is out of reach, want once: %q", n, r.stderr)
	}

	// Without a local copy, only what is on disk is known.
	if err := os.Remove(filepath.Join(m.app.Home, "shared-catalogue.json")); err != nil {
		t.Fatal(err)
	}
	m.expectInfo("demo", "demo\nCommands:   demo\nInstalled:  1.0.0\nTrack:      latest\n", "there is no local copy yet")
	m.mustPunch("remove", "demo")
	m.expectFailure([]string{"info", "demo"}, "there is no local copy yet")
}

func TestInfoOnAnInstalledPackageWhoseRecipeIsGone(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	writeFile(t, filepath.Join(m.recipes, "third.toml"), otherRecipe)
	m.runJob()
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	for _, path := range []string{filepath.Join(m.personal, "other.toml"), filepath.Join(m.recipes, "demo.toml")} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	m.runJob()
	m.now = m.now.Add(2 * time.Hour)
	m.expectInfo("demo", "demo\nCommands:   demo\nInstalled:  1.0.0\nTrack:      latest\n", `no Recipe for "demo"`)
	m.expectInfo("other", "other\nUpstream:   github.com/acme/demo\nCommands:   other\nInstalled:  1.0.0\nTrack:      latest\n", `no Recipe for "other"`)
}

func TestInfoOnRecipesThatCannotBeUsedHere(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("1.0.0"))
	m.app.Version = "0.4.0"
	m.app.Platform = recipe.LinuxARM64
	m.expectInfo("demo", `
demo
Upstream:  github.com/acme/demo
Recipe:    Shared Catalogue
Newest:    1.0.0
Commands:  demo
`, "demo has no build for linux-arm64")
	m.addPersonal("new", tooNewRecipe)
	m.expectInfo("new", "new\nRecipe:  Personal Catalogue\n", needsPunch)
	m.addPersonal("bad", "[github")
	m.expectInfo("bad", "bad\nRecipe:  Personal Catalogue\n", "the Recipe for bad in your Personal Catalogue is invalid")
}

func TestInfoSaysIfTheNewestVersionHasNoBuildForThisPlatform(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.release(githubtest.Release{Tag: "v2.0.0", Files: []githubtest.File{{Name: "demo-linux", Content: "linux"}}}, demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	r := m.mustPunch("info", "demo")
	if n := strings.Count(r.stderr, "2.0.0 has no build for macos-arm64"); n != 1 || strings.Contains(r.stdout, "Upgrade") {
		t.Errorf("printed %q and mentioned the missing build %d times, want once: %q", r.stdout, n, r.stderr)
	}
}

func TestInfoOnAWantedPackageThatIsNotInstalled(t *testing.T) {
	m := newSharedMachine(t, demoRelease("2.0.0"), demoRelease("1.0.0"))
	writeFile(t, m.wantedList(), "[packages]\ndemo = \"1\"\n")
	m.expectInfo("demo", `
demo
Upstream:   github.com/acme/demo
Recipe:     Shared Catalogue
Newest:     2.0.0
Commands:   demo
Installed:  no, but it is on the Wanted List; punch sync would install it
Track:      1.x
`)
}

func TestInfoOnAnUnknownNameFails(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.expectFailure([]string{"info", "nosuch"}, `no Recipe for "nosuch" in the Shared Catalogue`)
	m.expectFailure([]string{"info", "demo@1"}, `"demo@1" is not a valid Package name`)
	if r := m.punch("info"); r.code != 2 {
		t.Errorf("without a name, exited with %d, want 2", r.code)
	}
	if r := m.mustPunch("help"); !strings.Contains(r.stdout, "punch info <name>") {
		t.Error("the help does not include info")
	}
}

func TestInfoInACatalogueDirectory(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.expectInfo("demo", "demo\nUpstream:  github.com/acme/demo\nRecipe:    "+m.app.Catalogue+"\nNewest:    1.0.0\nCommands:  demo\n")
	m.expectFailure([]string{"info", "nosuch"}, `no Recipe for "nosuch"`)
}

func TestInfoLeavesASwitchThatWasKilledAsItIs(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	m.symlink("2.0.0", "unfinished")
	m.symlink("3.0.0", "incoming")
	writeFile(t, filepath.Join(m.app.Home, "packages", "demo", "3.0.0", "demo"), "")
	if r := m.mustPunch("info", "demo"); !strings.Contains(r.stdout, "Rollback:   to 1.0.0\n") {
		t.Errorf("printed %q", r.stdout)
	}
	m.expectVersionsOnDisk("1.0.0", "2.0.0", "3.0.0")
}

func TestInfoSaysIfThePreviousVersionIsUnclear(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	writeFile(t, filepath.Join(m.app.Home, "packages", "demo", "0.9.0", "demo"), "")
	r := m.mustPunch("info", "demo")
	expectSaid(t, r, "cannot tell which version of demo was the previous one")
	if strings.Contains(r.stdout, "Rollback") {
		t.Errorf("printed %q", r.stdout)
	}
}

func TestInfoOnADamagedPackageShowsTheRest(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	if err := os.RemoveAll(filepath.Join(m.app.Home, "packages", "demo", "1.0.0", ".punch")); err != nil {
		t.Fatal(err)
	}
	m.expectInfo("demo", `
demo
Upstream:   github.com/acme/demo
Recipe:     Shared Catalogue
Newest:     1.0.0
Installed:  1.0.0
Track:      latest
`, "cannot tell the commands of demo 1.0.0")
}

func TestInfoSaysIfTheNewestVersionOutsideTheTrackHasNoBuild(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo@1")
	m.release(githubtest.Release{Tag: "v2.0.0", Files: []githubtest.File{{Name: "demo-linux", Content: "linux"}}}, demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	expectSaid(t, m.mustPunch("info", "demo"), "2.0.0 has no build for macos-arm64")
}
