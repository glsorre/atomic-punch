package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/githubtest"
)

// extraRecipe is for a Package whose man pages and completions are separate files
// of its release.
const extraRecipe = `man = ["man/*.1"]
` + demoArchive + `
[extra-files]
man = "pages-{version}.tar.gz"
"complete/zsh" = "completions_zsh"

[completions.demo]
zsh = "complete/zsh"
`

func extraRelease(t *testing.T, version string) githubtest.Release {
	r := archiveRelease(version, ".tar.gz", tarball(t, entry{name: "top/demo", mode: 0o755, content: script(version)}))
	r.Files = append(r.Files,
		githubtest.File{Name: "pages-" + version + ".tar.gz", Content: tarball(t, entry{name: "./demo.1", mode: 0o644, content: "man " + version})},
		githubtest.File{Name: "completions_zsh", Content: "zsh " + version},
	)
	return r
}

func TestExtraFilesBecomePartOfThePackage(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", extraRecipe)
	m.publish(extraRelease(t, "1.0.0"))
	m.mustPunch("install", "demo")
	m.expectPrints("demo", "1.0.0")
	m.expectShared(manPage, "man 1.0.0")
	m.expectShared(zshCompletion, "zsh 1.0.0")

	if r := m.mustPunch("install", "demo"); strings.Contains(r.stderr, "Downloading") {
		t.Error("downloaded an intact Package again")
	}

	m.publish(extraRelease(t, "2.0.0"))
	m.mustPunch("upgrade", "demo")
	m.expectShared(manPage, "man 2.0.0")
	m.expectShared(zshCompletion, "zsh 2.0.0")
	m.mustPunch("rollback", "demo")
	m.expectShared(manPage, "man 1.0.0")
}

func TestExtraFileThatFailsItsChecksumIsRejected(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", extraRecipe)
	bad := extraRelease(t, "1.0.0")
	bad.Files[2].Digest = "sha256:" + strings.Repeat("0", 64)
	m.publish(bad)
	m.expectFailure([]string{"install", "demo"}, "completions_zsh", "checksum mismatch")
	m.expectNothingActive()
}

func TestExtraFileWithoutAChecksumIsRemembered(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", extraRecipe)
	release := extraRelease(t, "1.0.0")
	release.Files[2].NoDigest = true
	m.publish(release)
	if r := m.mustPunch("install", "demo"); !strings.Contains(r.stderr, "completions_zsh cannot be verified") {
		t.Errorf("got %q, want a warning about the file without a checksum", r.stderr)
	}
	m.mustPunch("remove", "demo")
	release.Files[2].Content = "swapped"
	m.publish(release)
	m.expectFailure([]string{"install", "demo"}, "completions_zsh", "checksum mismatch")
	m.expectNothingActive()
}

func TestReleaseWithoutItsExtraFileOnlyWarns(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", extraRecipe)
	release := extraRelease(t, "1.0.0")
	release.Files = append(release.Files[:1:1], release.Files[2])
	m.publish(release)
	if r := m.mustPunch("install", "demo"); !strings.Contains(r.stderr, "Warning: no man pages from man/*.1") {
		t.Errorf("got %q, want a warning about the man pages", r.stderr)
	}
	m.expectShared(zshCompletion, "zsh 1.0.0")
}

func TestExtraFileCannotReplaceOneOfThePackage(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", demoArchive+"[extra-files]\ndemo = \"completions_zsh\"\n")
	m.publish(extraRelease(t, "1.0.0"))
	m.expectFailure([]string{"install", "demo"}, "completions_zsh", "already has")
	m.expectNothingActive()
}

func TestExtraFilesComeFromTheSharedCatalogue(t *testing.T) {
	release := extraRelease(t, "1.0.0")
	release.Files[2].NoDigest = true // so the job computes the checksum
	m := newSharedMachine(t, demoRelease("1.0.0"))
	writeFile(t, filepath.Join(m.recipes, "demo.toml"), extraRecipe)
	m.release(release)
	m.now = m.now.Add(2 * time.Hour)
	if r := m.mustPunch("install", "demo"); strings.Contains(r.stderr, "Warning") {
		t.Errorf("got %q, want no warning", r.stderr)
	}
	m.expectShared(manPage, "man 1.0.0")
	m.expectShared(zshCompletion, "zsh 1.0.0")
}

// Each archive is harmless alone: the first one's link leads nowhere.
func TestExtraFileCannotMakeALinkLeadOutsideThePackage(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", demoArchive+"[extra-files]\nman = \"pages-{version}.tar.gz\"\n")
	release := archiveRelease("1.0.0", ".tar.gz", tarball(t,
		entry{name: "demo", mode: 0o755, content: script("1.0.0")},
		entry{name: "escape", link: "man/here/../../outside"},
	))
	release.Files = append(release.Files, githubtest.File{Name: "pages-1.0.0.tar.gz", Content: tarball(t,
		entry{name: "demo.1", mode: 0o644}, entry{name: "here", link: "."})})
	m.publish(release)
	m.expectFailure([]string{"install", "demo"}, "symlink", "escape")
	m.expectNothingActive()
}

func TestCompressedExtraFileIsKeptAsItIs(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", demoArchive+"[extra-files]\n\"doc/a.gz\" = \"a.gz\"\n\"doc/b.bz2\" = \"b.bz2\"\n")
	want := map[string]string{"a.gz": gzipped(t, "a"), "b.bz2": bzipped(t, "b")}
	release := archiveRelease("1.0.0", ".tar.gz", tarball(t, entry{name: "demo", mode: 0o755, content: script("1.0.0")}))
	for name, content := range want {
		release.Files = append(release.Files, githubtest.File{Name: name, Content: content})
	}
	m.publish(release)
	m.mustPunch("install", "demo")
	for name, content := range want {
		got, err := os.ReadFile(filepath.Join(m.app.Home, "packages", "demo", "1.0.0", "doc", name))
		if err != nil || string(got) != content {
			t.Errorf("%s holds %q (err %v), want it as published", name, got, err)
		}
	}
}
