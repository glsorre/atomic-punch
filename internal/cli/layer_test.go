package cli_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/glsorre/atomic-punch/internal/githubtest"
)

// buildImage makes everything installed so far a lower layer of a container image:
// like overlayfs, it then refuses to rename the directories that are in it.
func (m *machine) buildImage() {
	m.t.Helper()
	var layer []fs.FileInfo
	err := filepath.WalkDir(m.app.Home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		dir, err := os.Open(path)
		if err != nil {
			return err
		}
		m.t.Cleanup(func() { dir.Close() }) // while it is open, no other gets its inode
		info, err := dir.Stat()
		layer = append(layer, info)
		return err
	})
	if err != nil {
		m.t.Fatal(err)
	}
	m.app.Rename = func(from, to string) error {
		if info, err := os.Lstat(from); err == nil {
			for _, dir := range layer {
				if os.SameFile(info, dir) {
					return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
				}
			}
		}
		return os.Rename(from, to)
	}
}

func TestPackageFromAnImageLayerIsRemoved(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	m.buildImage()
	r := m.mustPunch("remove", "demo")
	if want := "Removed demo\n"; r.stdout != want || r.stderr != "" {
		t.Errorf("printed %q and %q, want just %q", r.stdout, r.stderr, want)
	}
	m.expectNothingActive()
	m.expectVersionsOnDisk()
}

func TestUnlistedPackageFromAnImageLayerIsPruned(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	writeFile(t, m.wantedList(), "[packages]\n")
	m.buildImage()
	m.mustPunch("sync", "--prune")
	m.expectNothingActive()
	m.expectVersionsOnDisk()
}

func TestOldVersionsFromAnImageLayerAreDiscarded(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	m.buildImage()
	m.publish(demoRelease("3.0.0"))
	if r := m.mustPunch("upgrade"); strings.Contains(r.stderr, "not all") {
		t.Errorf("warned %q", r.stderr)
	}
	m.expectVersionsOnDisk("2.0.0", "3.0.0")
	m.mustPunch("rollback", "demo")
	m.expectDemoPrints("demo 2.0.0")
	m.expectVersionsOnDisk("2.0.0")
}

func TestVersionFromAnImageLayerIsRolledBackFrom(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	m.buildImage()
	m.mustPunch("rollback", "demo")
	m.expectDemoPrints("demo 1.0.0")
	m.expectVersionsOnDisk("1.0.0")
}

// installDamagedTree installs demo 1.0.0, a Package with directories, and damages it, so that
// installing it again replaces it.
func (m *machine) installDamagedTree() {
	m.t.Helper()
	m.addRecipe("demo", archiveRecipe(".tar.gz", `demo = "bin/demo"`))
	m.publish(treeRelease(m.t, "1.0.0"))
	m.mustPunch("install", "demo")
	writeFile(m.t, m.dataFile("1.0.0"), "damaged")
}

func treeRelease(t *testing.T, version string) githubtest.Release {
	return archiveRelease(version, ".tar.gz", tarball(t,
		entry{name: "bin/demo", content: script("demo " + version), mode: 0o755},
		entry{name: "lib/deep/data", content: "data", mode: 0o644},
	))
}

// dataFile is a file of the given version of what treeRelease returns.
func (m *machine) dataFile(version string) string {
	return filepath.Join(m.versionDir(version), "lib", "deep", "data")
}

func (m *machine) versionDir(version string) string {
	return filepath.Join(m.app.Home, "packages", "demo", version)
}

func TestVersionFromAnImageLayerIsReinstalled(t *testing.T) {
	m := newMachine(t)
	m.installDamagedTree()
	m.buildImage()
	m.mustPunch("install", "demo")
	m.expectDemoPrints("demo 1.0.0")
	if got := readFile(t, m.dataFile("1.0.0")); got != "data" {
		t.Errorf("the damaged file has %q, want it replaced", got)
	}
	m.expectVersionsOnDisk("1.0.0")
}

// reinstallCases runs test for a damaged demo 1.0.0 from an image layer that is active,
// and for one that is the previous version. prepare returns a new machine with it.
func reinstallCases(t *testing.T, test func(t *testing.T, prepare func(t *testing.T) *machine, active string)) {
	for name, isActive := range map[string]bool{"active version": true, "previous version": false} {
		t.Run(name, func(t *testing.T) {
			active := "1.0.0"
			if !isActive {
				active = "2.0.0"
			}
			test(t, func(t *testing.T) *machine {
				m := newMachine(t)
				m.installDamagedTree()
				if !isActive {
					v1 := m.app.GitHubURL
					m.publish(treeRelease(t, "2.0.0"))
					m.mustPunch("install", "demo")
					m.app.GitHubURL = v1
				}
				m.buildImage()
				return m
			}, active)
		})
	}
}

func TestFailedReinstallFromAnImageLayerChangesNothing(t *testing.T) {
	reinstallCases(t, func(t *testing.T, prepare func(t *testing.T) *machine, active string) {
		for failing := 1; ; failing++ {
			m := prepare(t)
			list := readFile(t, m.wantedList())
			versions := m.versionsOnDisk()
			rename, count := m.app.Rename, 0
			m.app.Rename = func(from, to string) error {
				if count++; count == failing {
					return errors.New("disk trouble")
				}
				return rename(from, to)
			}
			r := m.punch("install", "demo@1.0.0")
			if count < failing {
				if failing < 5 {
					t.Errorf("there were only %d renames", count)
				}
				return
			}
			if r.code == 0 { // it was too late to fail
				m.expectDemoPrints("demo 1.0.0")
				continue
			}
			m.expectDemoPrints("demo " + active)
			m.expectListed("demo", active)
			m.expectWantedList(list)
			m.expectVersionsOnDisk(versions...)
			if got := readFile(t, m.dataFile("1.0.0")); got != "damaged" {
				t.Errorf("rename %d failed, and the version has %q now, want it as it was", failing, got)
			}
		}
	})
}

// killedDuring runs punch and returns machines as they would be if it had been killed
// just before or after any of its renames.
func (m *machine) killedDuring(args ...string) []*machine {
	m.t.Helper()
	var killed []*machine
	snapshot := func() {
		after := &machine{t: m.t, app: m.app}
		after.app.Home, after.app.Rename = filepath.Join(m.t.TempDir(), ".punch"), nil
		if err := os.CopyFS(after.app.Home, os.DirFS(m.app.Home)); err != nil {
			m.t.Fatal(err)
		}
		killed = append(killed, after)
	}
	rename := m.app.Rename
	if rename == nil {
		rename = os.Rename
	}
	m.app.Rename = func(from, to string) error {
		snapshot()
		err := rename(from, to)
		snapshot()
		return err
	}
	m.mustPunch(args...)
	return killed
}

func TestKilledReinstallFromAnImageLayerLeavesNoIncompleteVersion(t *testing.T) {
	reinstallCases(t, func(t *testing.T, prepare func(t *testing.T) *machine, active string) {
		m := prepare(t)
		killed := m.killedDuring("install", "demo@1.0.0")

		expectComplete := func(m *machine) {
			t.Helper()
			current := filepath.Join(m.app.Home, "packages", "demo", "current")
			if _, err := os.Lstat(current); os.IsNotExist(err) {
				m.expectListed()
				return
			}
			for _, file := range []string{"bin/demo", "lib/deep/data"} {
				if _, err := os.Stat(filepath.Join(current, file)); err != nil {
					t.Errorf("a version without all its files is active: %v", err)
				}
			}
		}
		for _, after := range killed {
			expectComplete(after)
			after.punch("rollback", "demo") // it may refuse
			expectComplete(after)
			after.mustPunch("install", "demo@1.0.0")
			after.expectDemoPrints("demo 1.0.0")
			if got := readFile(t, after.dataFile("1.0.0")); got != "data" {
				t.Errorf("the damaged file has %q after another install, want it replaced", got)
			}
		}
	})
}

func TestKilledReinstallFromAnImageLayerKeepsThePreviousVersion(t *testing.T) {
	m := newMachine(t)
	m.installThenUpgrade()
	writeFile(t, m.command("demo"), "damaged")
	m.buildImage()
	for _, after := range m.killedDuring("install", "demo") {
		after.mustPunch("install", "demo")
		after.expectDemoPrints("demo 2.0.0")
		after.mustPunch("rollback", "demo")
		after.expectDemoPrints("demo 1.0.0")
	}
}

func TestKilledRemoveLeavesNoSkippedVersion(t *testing.T) {
	for name, isInImage := range map[string]bool{"image layer": true, "ordinary directory": false} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.installThenUpgrade()
			m.mustPunch("rollback", "demo")
			if isInImage {
				m.buildImage()
			}
			removed := 0
			for _, after := range m.killedDuring("remove", "demo") {
				if after.mustPunch("list").stdout != "" {
					continue // it was killed too early
				}
				removed++
				after.mustPunch("install", "demo@1.0.0")
				if !isInImage {
					after.expectVersionsOnDisk("1.0.0")
				}
				writeFile(t, after.wantedList(), "[packages]\ndemo = \"latest\"\n")
				after.mustPunch("upgrade")
				after.expectDemoPrints("demo 2.0.0")
			}
			if removed == 0 {
				t.Error("no kill came after the removal")
			}
		})
	}
}

func TestKilledRemoveFromAnOrdinaryDirectoryLeavesNoFiles(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.mustPunch("install", "demo")
	for _, after := range m.killedDuring("remove", "demo") {
		if after.mustPunch("list").stdout == "" {
			after.mustPunch("install", "other") // any change cleans up
			after.expectVersionsOnDisk()
		}
	}
}
