package cli_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncInstallsEverythingOnACopiedWantedList(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"), withOther(demoRelease("1.1.0"), "other 1.1.0"),
		withOther(demoRelease("2.0.0"), "other 2.0.0"))
	const copied = "# Mine\n[packages]\nother = \"latest\"\ndemo = \"1\"\n"
	writeFile(t, m.wantedList(), copied)

	if r, want := m.mustPunch("sync"), "Installed demo 1.1.0\nInstalled other 2.0.0\n"; r.stdout != want {
		t.Errorf("printed %q, want %q", r.stdout, want)
	}
	m.expectDemoPrints("demo 1.1.0")
	m.expectPrints("other", "other 2.0.0")
	m.expectWantedList(copied)

	r := m.mustPunch("sync")
	if want := "demo 1.1.0 is up to date\nother 2.0.0 is up to date\n"; r.stdout != want || r.stderr != "" {
		t.Errorf("the second time, printed %q and %q, want just %q", r.stdout, r.stderr, want)
	}
	m.expectListed("demo", "1.1.0", "other", "2.0.0")
	m.expectVersionsOnDisk("1.1.0")
}

func TestSyncBringsInstalledPackagesUpToDateWithinTheirTracks(t *testing.T) {
	for track, want := range map[string]string{
		"latest": "3.0.0", // behind the newest
		"2":      "2.1.0", // behind within the line
		"1":      "1.1.0", // outside, and newer
		"3":      "3.0.0", // outside, and older
		"1.0.0":  "1.0.0", // outside an exact version
	} {
		t.Run(track, func(t *testing.T) {
			m := newMachine(t)
			m.publish(demoRelease("1.0.0"), demoRelease("1.1.0"), demoRelease("2.0.0"), demoRelease("2.1.0"), demoRelease("3.0.0"))
			m.mustPunch("install", "demo@2.0.0")
			list := "[packages]\ndemo = \"" + track + "\"\n"
			writeFile(t, m.wantedList(), list)
			for range 2 {
				m.mustPunch("sync")
				m.expectDemoPrints("demo " + want)
				m.expectWantedList(list)
			}
			if r := m.mustPunch("sync"); r.stdout != "demo "+want+" is up to date\n" {
				t.Errorf("printed %q", r.stdout)
			}
		})
	}
}

func TestSyncRemovesUnlistedPackagesOnlyWithPrune(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	const list = "[packages]\ndemo = \"latest\"\n"
	writeFile(t, m.wantedList(), list)

	r := m.mustPunch("sync")
	if want := "other 1.0.0 is not on the Wanted List; punch sync --prune would remove it\ndemo 1.0.0 is up to date\n"; r.stdout != want {
		t.Errorf("printed %q, want %q", r.stdout, want)
	}
	m.expectListed("demo", "1.0.0", "other", "1.0.0")

	r = m.mustPunch("sync", "--prune")
	if want := "Removed other\ndemo 1.0.0 is up to date\n"; r.stdout != want {
		t.Errorf("printed %q, want %q", r.stdout, want)
	}
	m.expectListed("demo", "1.0.0")
	m.expectNoCommand("other")
	m.expectWantedList(list)
}

func TestPruneFreesCommandsForWantedPackages(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.addRecipe("fork", demoRecipe+"\n[commands]\ndemo = \"fork\"\n")
	writeFile(t, m.wantedList(), "[packages]\nfork = \"latest\"\n")
	m.expectFailure([]string{"sync"}, "cannot install fork", "belongs to the Package demo")
	m.mustPunch("sync", "--prune")
	m.expectDemoPrints("demo 1.0.0")
	m.expectListed("fork", "1.0.0")
}

func TestSyncWithoutAUsableWantedListChangesNothing(t *testing.T) {
	m := newMachine(t)
	m.expectFailure([]string{"sync"}, "no Wanted List", m.wantedList())
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	for _, list := range []string{"", "[package]\ndemo = \"1\"\n", "[packages\n"} {
		writeFile(t, m.wantedList(), list)
		m.expectFailure([]string{"sync", "--prune"}, "Wanted List", m.wantedList())
		m.expectListed("demo", "1.0.0")
	}
	if err := os.Remove(m.wantedList()); err != nil {
		t.Fatal(err)
	}
	m.expectFailure([]string{"sync", "--prune"}, "no Wanted List")
	m.expectListed("demo", "1.0.0")

	// An empty list is a wish to have no Packages.
	writeFile(t, m.wantedList(), "[packages]\n")
	m.mustPunch("sync", "--prune")
	m.expectNothingActive()
}

func TestOnePackageThatCannotBeSyncedDoesNotStopTheOthers(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(badChecksum(demoRelease("1.0.0")), "other 1.0.0"))
	writeFile(t, m.wantedList(), "[packages]\n\"../bad\" = \"1\"\ndemo = \"1\"\nnosuch = \"1\"\nother = \"1\"\nuntracked = 1\n")
	r := m.punch("sync")
	if r.code != 1 {
		t.Errorf("exited with %d, want 1", r.code)
	}
	if want := "Installed other 1.0.0\n"; r.stdout != want {
		t.Errorf("printed %q, want %q", r.stdout, want)
	}
	for _, want := range []string{"cannot install ../bad", "not a valid Package name", "cannot install demo", "checksum",
		"cannot install nosuch", "no Recipe", "cannot install untracked", "must be a string", "4 of 5 Packages"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("said %q, want a mention of %q", r.stderr, want)
		}
	}
	m.expectListed("other", "1.0.0")
}

func TestSyncSkipsTheVersionRolledBackFromUntilANewerOneAppears(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	m.mustPunch("rollback", "demo")
	r := m.mustPunch("sync")
	if want := "demo stays at 1.0.0: you rolled back from 2.0.0, and there is nothing newer\n"; r.stdout != want {
		t.Errorf("printed %q, want %q", r.stdout, want)
	}
	m.expectDemoPrints("demo 1.0.0")
	m.publish(demoRelease("2.0.0"), demoRelease("2.0.1"))
	m.mustPunch("sync")
	m.expectDemoPrints("demo 2.0.1")
}

func TestSyncReinstallsAPackageWhoseFilesAreGone(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	files := filepath.Join(m.app.Home, "packages", "demo", "1.0.0")
	if err := os.RemoveAll(files); err != nil {
		t.Fatal(err)
	}
	m.mustPunch("sync")
	m.expectDemoPrints("demo 1.0.0")

	// The skip holds even then, but having nothing else must not pass for success.
	m.publish(demoRelease("1.0.0"), demoRelease("2.0.0"))
	m.mustPunch("sync")
	m.mustPunch("rollback", "demo")
	if err := os.RemoveAll(files); err != nil {
		t.Fatal(err)
	}
	m.mustPunch("sync")
	m.expectDemoPrints("demo 1.0.0")
	if err := os.RemoveAll(files); err != nil {
		t.Fatal(err)
	}
	m.publish(demoRelease("2.0.0"))
	m.expectFailure([]string{"sync"}, "cannot install demo", "rolled back from 2.0.0")
	m.expectListed()
}

func TestSkippedVersionDoesNotKeepAPackageOutsideItsTrack(t *testing.T) {
	for _, command := range []string{"sync", "upgrade"} {
		t.Run(command, func(t *testing.T) {
			m := newMachine(t)
			m.publish(demoRelease("1.0.0"), demoRelease("2.0.0"), demoRelease("2.1.0"))
			m.mustPunch("install", "demo@1")
			m.mustPunch("install", "demo@2")
			m.mustPunch("rollback", "demo") // the Track is still 2
			for range 2 {
				m.mustPunch(command)
				m.expectDemoPrints("demo 2.0.0")
				m.expectVersionsOnDisk("1.0.0", "2.0.0")
			}
		})
	}
}

func TestSyncExplainsThePathOnceOnANewMachine(t *testing.T) {
	m := newMachine(t)
	m.app.SearchPath = "/usr/bin"
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	writeFile(t, m.wantedList(), "[packages]\ndemo = \"1\"\nother = \"1\"\n")
	if r := m.mustPunch("sync"); strings.Count(r.stderr, "is not on your PATH") != 1 {
		t.Errorf("said %q, want one mention of the PATH", r.stderr)
	}
	if r := m.mustPunch("sync"); r.stderr != "" {
		t.Errorf("the second time, said %q", r.stderr)
	}
}

func TestInterruptedSyncStops(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	writeFile(t, m.wantedList(), "[packages]\ndemo = \"1\"\nother = \"1\"\n")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m.publishServing("1.0.0", "", breakOff(func(req *http.Request) {
		cancel()
		<-req.Context().Done()
	}))
	var stderr bytes.Buffer
	m.app.Stdout, m.app.Stderr = io.Discard, &stderr
	if code := m.app.Run(ctx, []string{"sync"}); code != 1 {
		t.Errorf("exited with %d, want 1", code)
	}
	if got := stderr.String(); strings.Contains(got, "cannot install other") || !strings.Contains(got, "run punch sync again") {
		t.Errorf("said %q", got)
	}
	m.expectNothingActive()
}

func TestSyncRejectsOtherArguments(t *testing.T) {
	m := newMachine(t)
	for _, args := range [][]string{{"sync", "demo"}, {"sync", "--prune", "demo"}} {
		if r := m.punch(args...); r.code != 2 {
			t.Errorf("punch %v exited with %d, want 2", args, r.code)
		}
	}
}

type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestPruneKeepsAPackageThatIsListedMeanwhile(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	writeFile(t, m.wantedList(), "[packages]\n")

	const list = "[packages]\nother = \"latest\"\n"
	var stderr bytes.Buffer
	m.app.Stderr = &stderr
	m.app.Stdout = writerFunc(func(p []byte) (int, error) { // after demo is removed
		writeFile(t, m.wantedList(), list)
		return len(p), nil
	})
	if code := m.app.Run(t.Context(), []string{"sync", "--prune"}); code != 1 || !strings.Contains(stderr.String(), "cannot remove other") {
		t.Errorf("exited with %d and said %q", code, stderr.String())
	}
	m.expectListed("other", "1.0.0")
	m.expectWantedList(list)
}

func TestNothingIsPrunedUnlessEveryWantedPackageHasAUsableRecipe(t *testing.T) {
	for problem, test := range map[string]struct{ entry, message string }{
		"mistyped name":     {`dmeo = "1"`, `no Recipe for "dmeo"`},
		"invalid name":      {`"../demo" = "1"`, "not a valid Package name"},
		"invalid Track":     {`other = "v1"`, "not a version"},
		"invalid Recipe":    {`broken = "1"`, "broken.toml"},
		"no build for here": {`linux = "1"`, "linux has no build for"},
	} {
		t.Run(problem, func(t *testing.T) {
			m := newMachine(t)
			m.addRecipe("other", otherRecipe)
			m.addRecipe("third", otherRecipe)
			m.addRecipe("broken", "[github")
			m.addRecipe("linux", strings.ReplaceAll(otherRecipe, "macos-arm64", "linux-arm64"))
			m.publish(withOther(demoRelease("1.0.0"), "1.0.0"))
			m.mustPunch("install", "demo")
			// The one with the problem is not the only one wanted.
			m.addRecipe("third", strings.ReplaceAll(otherRecipe, "other-mac", "demo-mac"))
			writeFile(t, m.wantedList(), "[packages]\n"+test.entry+"\nthird = \"1\"\n")

			m.expectFailure([]string{"sync", "--prune"}, "no Package was removed", test.message)
			m.expectDemoPrints("demo 1.0.0")
			m.expectListed("demo", "1.0.0", "third", "1.0.0")
		})
	}
}
