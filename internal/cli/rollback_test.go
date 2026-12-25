package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/glsorre/atomic-punch/internal/githubtest"
)

// installThenUpgrade installs demo 1.0.0 and upgrades it to 2.0.0.
func (m *machine) installThenUpgrade() {
	m.t.Helper()
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.publish(demoRelease("1.0.0"), demoRelease("2.0.0"))
	m.mustPunch("upgrade")
}

func TestRollbackReturnsToThePreviousVersionOffline(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	list := readFile(t, m.wantedList())
	m.app.GitHubURL = "http://127.0.0.1:1"
	m.app.Catalogue = ""

	r := m.mustPunch("rollback", "demo")
	if want := "Rolled back demo from 2.0.0 to 1.0.0\n"; r.stdout != want || r.stderr != "" {
		t.Errorf("printed %q and %q, want just %q", r.stdout, r.stderr, want)
	}
	m.expectDemoPrints("demo 1.0.0")
	m.expectListed("demo", "1.0.0")
	m.expectWantedList(list)
}

func TestRollbackRestoresAllLinks(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", bundledRecipe)
	v1 := archiveRelease("1.0.0", ".tar.gz", tarball(t, bundledEntries("1.0.0")...))
	m.publish(v1)
	m.mustPunch("install", "demo")
	page := readFile(t, m.share(manPage))

	// The next version has another command and no man page.
	m.addRecipe("demo", archiveRecipe(".tar.gz", `demo2 = "demo2"`))
	m.publish(archiveRelease("2.0.0", ".tar.gz", tarball(t, entry{name: "demo2", content: script("demo 2.0.0"), mode: 0o755})))
	m.mustPunch("upgrade")
	m.expectNoCommand("demo")
	m.expectNotShared(manPage)

	m.mustPunch("rollback", "demo")
	m.expectDemoPrints("1.0.0")
	m.expectNoCommand("demo2")
	m.expectShared(manPage, page)
}

func TestRollbackWithoutAPreviousVersionChangesNothing(t *testing.T) {
	m := newMachine(t)
	m.expectFailure([]string{"rollback", "demo"}, "demo is not installed")
	m.expectFailure([]string{"rollback", "../demo"}, "not a valid Package name")

	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.expectFailure([]string{"rollback", "demo"}, "demo has no previous version")
	m.expectDemoPrints("demo 1.0.0")

	m.publish(demoRelease("2.0.0"))
	m.mustPunch("upgrade")
	m.mustPunch("rollback", "demo")
	// The version rolled back from is not a previous one.
	m.expectFailure([]string{"rollback", "demo"}, "demo has no previous version")
	m.expectDemoPrints("demo 1.0.0")
	m.expectVersionsOnDisk("1.0.0")
}

func TestRollbackToADamagedVersionChangesNothing(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	if err := os.Remove(filepath.Join(m.app.Home, "packages", "demo", "1.0.0", "demo")); err != nil {
		t.Fatal(err)
	}
	m.expectFailure([]string{"rollback", "demo"}, "cannot roll back demo", "1.0.0")
	m.expectDemoPrints("demo 2.0.0")
	m.expectVersionsOnDisk("1.0.0", "2.0.0")
}

func TestRollbackDoesNotTakeACommandFromAnotherPackage(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", archiveRecipe(".tar.gz", `shared = "shared"`))
	archive := func(version, command string) githubtest.Release {
		return archiveRelease(version, ".tar.gz", tarball(t, entry{name: command, content: script(version), mode: 0o755}))
	}
	m.publish(archive("1.0.0", "shared"))
	m.mustPunch("install", "demo")
	m.addRecipe("demo", archiveRecipe(".tar.gz", `demo = "demo"`))
	m.publish(archive("2.0.0", "demo"))
	m.mustPunch("upgrade")
	m.addRecipe("other", archiveRecipe(".tar.gz", `shared = "shared"`))
	m.publish(archive("3.0.0", "shared"))
	m.mustPunch("install", "other")

	m.expectFailure([]string{"rollback", "demo"}, "shared", "belongs to the Package other")
	m.expectPrints("shared", "3.0.0")
	m.expectDemoPrints("2.0.0")
}

func TestUpgradeSkipsTheVersionRolledBackFromUntilANewerOneAppears(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	list := readFile(t, m.wantedList())
	m.mustPunch("rollback", "demo")

	// A version in between is no reason to resume.
	m.publish(demoRelease("1.0.0"), demoRelease("1.5.0"), demoRelease("2.0.0"))
	for _, upgrade := range [][]string{{"upgrade"}, {"upgrade", "demo"}} {
		r := m.mustPunch(upgrade...)
		if want := "demo stays at 1.0.0: you rolled back from 2.0.0, and there is nothing newer\n"; r.stdout != want {
			t.Errorf("printed %q, want %q", r.stdout, want)
		}
		m.expectDemoPrints("demo 1.0.0")
	}
	m.expectWantedList(list)

	m.publish(demoRelease("1.0.0"), demoRelease("2.0.0"), demoRelease("2.0.1"))
	m.mustPunch("upgrade")
	m.expectDemoPrints("demo 2.0.1")
	m.expectVersionsOnDisk("1.0.0", "2.0.1")
}

func TestSkippedVersionOutsideTheTrackDoesNotHoldBackUpgrades(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	m.mustPunch("rollback", "demo")
	m.mustPunch("install", "demo@1")
	m.publish(demoRelease("1.0.0"), demoRelease("1.1.0"), demoRelease("2.0.0"))
	m.mustPunch("upgrade")
	m.expectDemoPrints("demo 1.1.0")
}

func TestSkippedExactVersionIsNotReinstalled(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"), demoRelease("2.0.0"))
	m.mustPunch("install", "demo@1.0.0")
	m.mustPunch("install", "demo@2.0.0")
	m.mustPunch("rollback", "demo")
	m.mustPunch("upgrade")
	m.expectDemoPrints("demo 1.0.0")
}

func TestInstallingTheSkippedVersionClearsTheSkip(t *testing.T) {
	for _, argument := range []string{"demo", "demo@2.0.0"} {
		t.Run(argument, func(t *testing.T) {
			m := newMachine(t)
			m.installThenUpgrade()
			m.mustPunch("rollback", "demo")
			m.mustPunch("install", argument)
			m.expectDemoPrints("demo 2.0.0")

			// Without the skip, upgrades lead to that version again.
			m.mustPunch("install", "demo@1")
			writeFile(t, m.wantedList(), "[packages]\ndemo = \"latest\"\n")
			m.mustPunch("upgrade")
			m.expectDemoPrints("demo 2.0.0")
		})
	}
}

func TestFailedInstallOfTheSkippedVersionKeepsTheSkip(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	m.mustPunch("rollback", "demo")
	m.publish(badChecksum(demoRelease("2.0.0")))
	m.expectFailure([]string{"install", "demo"}, "checksum")
	m.publish(demoRelease("2.0.0"))
	m.mustPunch("upgrade")
	m.expectDemoPrints("demo 1.0.0")
}

// symlink makes a link in demo's directory, as if punch had been killed.
func (m *machine) symlink(target, name string) {
	m.t.Helper()
	link := filepath.Join(m.app.Home, "packages", "demo", name)
	if err := os.RemoveAll(link); err != nil {
		m.t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		m.t.Fatal(err)
	}
}

func TestRollbackKilledBeforeTheSwitchDidNotHappen(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	m.symlink("2.0.0", "skipped")
	m.publish(demoRelease("3.0.0"))
	m.mustPunch("upgrade")
	m.expectVersionsOnDisk("2.0.0", "3.0.0")
	m.mustPunch("rollback", "demo")
	m.expectDemoPrints("demo 2.0.0")
}

func TestRollbackKilledAfterTheSwitchIsFinished(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	m.symlink("2.0.0", "skipped")
	m.symlink("2.0.0", "unfinished")
	m.symlink("1.0.0", "current")
	m.mustPunch("upgrade")
	m.expectDemoPrints("demo 1.0.0")
	m.expectVersionsOnDisk("1.0.0")
}

func TestRollbackIgnoresAVersionThatNeverBecameActive(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	// As if punch had been killed just before it made 3.0.0 active.
	m.symlink("2.0.0", "unfinished")
	m.symlink("3.0.0", "incoming")
	writeFile(t, filepath.Join(m.app.Home, "packages", "demo", "3.0.0", "demo"), "")
	m.mustPunch("rollback", "demo")
	m.expectDemoPrints("demo 1.0.0")
	m.expectVersionsOnDisk("1.0.0")
}

func TestRollbackNeverReturnsToTheSkippedVersion(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	m.mustPunch("rollback", "demo")
	// As if deleting the version rolled back from had failed.
	left := filepath.Join(m.app.Home, "packages", "demo", "2.0.0")
	if err := os.CopyFS(left, os.DirFS(filepath.Join(m.app.Home, "packages", "demo", "1.0.0"))); err != nil {
		t.Fatal(err)
	}
	m.expectFailure([]string{"rollback", "demo"}, "demo has no previous version")
	m.expectDemoPrints("demo 1.0.0")
}
