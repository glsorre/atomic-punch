package cli_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulikunitz/xz"

	"github.com/glsorre/atomic-punch/internal/githubtest"
)

// entry is one member of a test archive: a file, unless link or hardLink names
// what it links to.
type entry struct {
	name     string
	mode     fs.FileMode
	content  string
	link     string
	hardLink string
}

func tarball(t *testing.T, entries ...entry) string {
	t.Helper()
	return gzipped(t, plainTarball(t, entries))
}

func gzipped(t *testing.T, content string) string {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := io.WriteString(w, content); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// bzipped uses the system's bzip2, since Go can only decompress the format.
func bzipped(t *testing.T, content string) string {
	t.Helper()
	cmd := exec.Command("bzip2", "--compress", "--stdout")
	cmd.Stdin = strings.NewReader(content)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("running bzip2, which this test needs: %v", err)
	}
	return string(out)
}

func bzip2Tarball(t *testing.T, entries ...entry) string {
	t.Helper()
	return bzipped(t, plainTarball(t, entries))
}

func plainTarball(t *testing.T, entries []entry) string {
	t.Helper()
	var buf bytes.Buffer
	writeTar(t, nopCloser{&buf}, entries)
	return buf.String()
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func xzTarball(t *testing.T, entries ...entry) string {
	t.Helper()
	var buf bytes.Buffer
	// Like large archives, it has several blocks.
	compressed, err := xz.WriterConfig{BlockSize: 1024}.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	writeTar(t, compressed, entries)
	return buf.String()
}

// writeTar writes a tar archive to compressed, which it then closes.
func writeTar(t *testing.T, compressed io.WriteCloser, entries []entry) {
	t.Helper()
	w := tar.NewWriter(compressed)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: int64(e.mode), Size: int64(len(e.content)), Typeflag: tar.TypeReg}
		if e.link != "" {
			h.Typeflag, h.Linkname = tar.TypeSymlink, e.link
		}
		if e.hardLink != "" {
			h.Typeflag, h.Linkname = tar.TypeLink, e.hardLink
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
}

func zipball(t *testing.T, entries ...entry) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name}
		h.SetMode(e.mode)
		content := e.content
		if e.link != "" {
			h.SetMode(fs.ModeSymlink | 0o777)
			content = e.link
		}
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

type archiver = func(*testing.T, ...entry) string

var (
	tarArchivers = map[string]archiver{".tar.gz": tarball, ".tar.bz2": bzip2Tarball, ".tbz2": bzip2Tarball, ".tar.xz": xzTarball}
	archivers    = map[string]archiver{".tar.gz": tarball, ".tar.bz2": bzip2Tarball, ".tar.xz": xzTarball, ".zip": zipball}
)

// archiveRecipe describes a Package published as demo-<version><extension>.
func archiveRecipe(extension, commands string) string {
	return `
[github]
repo = "acme/demo"
tag = "v{version}"

[files]
macos-arm64 = "demo-{version}` + extension + `"

[commands]
` + commands
}

func archiveRelease(version, extension, content string) githubtest.Release {
	return githubtest.Release{Tag: "v" + version, Files: []githubtest.File{
		{Name: "demo-" + version + extension, Content: content},
	}}
}

func (m *machine) addRecipe(name, text string) {
	m.t.Helper()
	writeFile(m.t, filepath.Join(m.app.Catalogue, name+".toml"), text)
}

func (m *machine) expectPrints(command, want string) {
	m.t.Helper()
	out, err := exec.Command(m.command(command)).Output()
	if err != nil {
		m.t.Fatalf("running %s: %v", command, err)
	}
	if got := strings.TrimSpace(string(out)); got != want {
		m.t.Errorf("%s printed %q, want %q", command, got, want)
	}
}

func (m *machine) expectNoCommand(name string) {
	m.t.Helper()
	if _, err := os.Lstat(m.command(name)); !os.IsNotExist(err) {
		m.t.Errorf("the %s command exists (err %v), want it absent", name, err)
	}
}

func script(prints string) string { return "#!/bin/sh\necho " + prints + "\n" }

// A command that finds a file of its Package from where it really is, as
// Neovim does for its runtime files.
const treeCommand = `#!/bin/sh
self=$(readlink -f "$0")
cat "$(dirname "$self")/../share/greeting"
`

func TestDirectoryTreeRunsThroughItsLink(t *testing.T) {
	for extension, archive := range archivers {
		t.Run(extension, func(t *testing.T) {
			m := newMachine(t)
			m.addRecipe("demo", archiveRecipe(extension, `demo = "bin/demo"`))
			m.publish(archiveRelease("1.0.0", extension, archive(t,
				entry{name: "demo-mac/bin/demo-real", mode: 0o755, content: treeCommand},
				entry{name: "demo-mac/bin/demo", link: "demo-real"},
				entry{name: "demo-mac/share/greeting", mode: 0o644, content: "hello"},
			)))
			m.mustPunch("install", "demo")
			m.expectPrints("demo", "hello")
			m.expectListed("demo", "1.0.0")

			dir := filepath.Join(m.app.Home, "packages", "demo", "1.0.0")
			if target, err := os.Readlink(filepath.Join(dir, "bin", "demo")); target != "demo-real" {
				t.Errorf("the symlink in the archive became %q (err %v)", target, err)
			}
			info, err := os.Stat(filepath.Join(dir, "share", "greeting"))
			if err != nil || info.Mode().Perm()&0o111 != 0 {
				t.Errorf("the data file is %v (err %v), want it not executable", info, err)
			}
		})
	}
}

func TestArchiveWithoutTopDirectory(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", archiveRecipe(".tar.gz", `demo = "demo"`))
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t,
		entry{name: "./demo", mode: 0o755, content: script("flat")},
		entry{name: "./LICENSE", mode: 0o644},
	)))
	m.mustPunch("install", "demo")
	m.expectPrints("demo", "flat")
}

func TestHardLinkInArchiveIsPreserved(t *testing.T) {
	for extension, archive := range tarArchivers {
		t.Run(extension, func(t *testing.T) {
			m := newMachine(t)
			m.addRecipe("demo", archiveRecipe(extension, `demo = "bin/demo"`))
			m.publish(archiveRelease("1.0.0", extension, archive(t,
				entry{name: "top/lib/real", mode: 0o755, content: script("linked")},
				entry{name: "top/bin/demo", hardLink: "top/lib/real"},
			)))
			m.mustPunch("install", "demo")
			m.expectPrints("demo", "linked")
		})
	}
}

func TestEntriesOutsideThePackageAreRejected(t *testing.T) {
	good := entry{name: "top/demo", mode: 0o755, content: script("demo")}
	outside := filepath.Join(t.TempDir(), "outside")
	tests := map[string][]entry{
		"parent path":              {{name: "../escaped", mode: 0o644, content: "x"}},
		"parent path further down": {{name: "top/../../escaped", mode: 0o644, content: "x"}},
		"absolute path":            {{name: outside, mode: 0o644, content: "x"}},
		"absolute symlink":         {{name: "top/link", link: "/etc/passwd"}},
		"symlink to a parent":      {{name: "top/link", link: "../../../../bin"}},
		"symlink to nothing yet":   {{name: "top/link", link: "../../../../nosuch"}},
		"symlink past nothing":     {{name: "top/link", link: "nosuch/../../../../bin"}},
		"symlink beside the top":   {{name: "top/link", link: "../other"}},
		"symlink through a symlink": {
			{name: "top/a/b/c", mode: 0o644},
			{name: "top/deep", link: "a/b"},
			{name: "top/link", link: "deep/../../../.."},
		},
		"file through a symlink": {
			{name: "top/link", link: filepath.Dir(outside)},
			{name: "top/link/outside", mode: 0o644, content: "x"},
		},
		"file over a symlink": {
			{name: "top/link", link: outside},
			{name: "top/link", mode: 0o644, content: "x"},
		},
	}
	for name, bad := range tests {
		for extension, archive := range archivers {
			t.Run(name+extension, func(t *testing.T) {
				m := newMachine(t)
				m.addRecipe("demo", archiveRecipe(extension, `demo = "demo"`))
				m.publish(archiveRelease("1.0.0", extension, archive(t, append([]entry{good}, bad...)...)))
				m.expectFailure([]string{"install", "demo"}, "demo-1.0.0"+extension, filepath.Base(bad[len(bad)-1].name))
				m.expectNothingActive()
				if _, err := os.Lstat(outside); !os.IsNotExist(err) {
					t.Errorf("a file was written outside the Package (err %v)", err)
				}
			})
		}
	}
	t.Run("hard link", func(t *testing.T) {
		secret := filepath.Join(t.TempDir(), "secret")
		writeFile(t, secret, "x")
		for _, target := range []string{secret, "../../../../catalogue/demo.toml"} {
			for extension, archive := range tarArchivers {
				m := newMachine(t)
				m.addRecipe("demo", archiveRecipe(extension, `demo = "demo"`))
				m.publish(archiveRelease("1.0.0", extension, archive(t, good, entry{name: "top/link", hardLink: target})))
				m.expectFailure([]string{"install", "demo"}, "demo-1.0.0"+extension, "top/link")
				m.expectNothingActive()
			}
		}
	})
}

func TestCommandOfAnotherPackageIsRefused(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	// "rival" provides a free command as well, which must not appear either.
	m.addRecipe("rival", archiveRecipe(".zip", "another = \"another\"\ndemo = \"demo\"\n"))
	m.publish(archiveRelease("2.0.0", ".zip", zipball(t,
		entry{name: "another", mode: 0o755, content: script("another")},
		entry{name: "demo", mode: 0o755, content: script("rival")},
	)))
	r := m.punch("install", "rival")
	if r.code == 0 || !strings.Contains(r.stderr, "command demo already belongs to the Package demo") {
		t.Errorf("got exit code %d and %q, want a refusal naming the owner", r.code, r.stderr)
	}
	if strings.Contains(r.stderr, "Downloading") {
		t.Error("downloaded the Package before refusing it")
	}
	m.expectPrints("demo", "demo 1.0.0")
	m.expectNoCommand("another")
	m.expectListed("demo", "1.0.0")
}

func TestDamagedPackageStillOwnsItsCommand(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	if err := os.Remove(filepath.Join(m.app.Home, "packages", "demo", "1.0.0", "demo")); err != nil {
		t.Fatal(err)
	}
	m.addRecipe("rival", archiveRecipe(".zip", `demo = "demo"`))
	rival := archiveRelease("2.0.0", ".zip", zipball(t, entry{name: "demo", mode: 0o755, content: script("rival")}))
	m.publish(rival)
	m.expectFailure([]string{"install", "rival"}, "belongs to the Package demo")

	// Once the whole Package is gone, nobody owns the command.
	if err := os.RemoveAll(filepath.Join(m.app.Home, "packages", "demo")); err != nil {
		t.Fatal(err)
	}
	m.mustPunch("install", "rival")
	m.expectPrints("demo", "rival")
}

func TestUpgradeReplacesAllCommandsOfThePackage(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", archiveRecipe(".zip", "one = \"one\"\ntwo = \"two\"\n"))
	m.publish(archiveRelease("1.0.0", ".zip", zipball(t,
		entry{name: "one", mode: 0o755, content: script("one 1.0.0")},
		entry{name: "two", mode: 0o755, content: script("two 1.0.0")},
	)))
	m.mustPunch("install", "demo")
	m.expectPrints("one", "one 1.0.0")
	m.expectPrints("two", "two 1.0.0")
	m.expectListed("demo", "1.0.0")

	m.addRecipe("demo", archiveRecipe(".zip", "one = \"bin/one\"\nthree = \"bin/three\"\n"))
	m.publish(archiveRelease("2.0.0", ".zip", zipball(t,
		entry{name: "bin/one", mode: 0o755, content: script("one 2.0.0")},
		entry{name: "bin/three", mode: 0o755, content: script("three 2.0.0")},
		entry{name: "README", mode: 0o644},
	)))
	m.mustPunch("install", "demo")
	m.expectPrints("one", "one 2.0.0")
	m.expectPrints("three", "three 2.0.0")
	m.expectNoCommand("two")
	m.expectListed("demo", "2.0.0")
}

func TestArchiveWithoutTheRecipesCommandIsRefused(t *testing.T) {
	tests := map[string]struct {
		entry entry
		want  string
	}{
		"missing":        {entry{name: "top/other", mode: 0o755}, "no bin/demo"},
		"not executable": {entry{name: "top/bin/demo", mode: 0o644}, "bin/demo is not an executable file"},
		"a directory":    {entry{name: "top/bin/demo/file", mode: 0o755}, "bin/demo is not an executable file"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.addRecipe("demo", archiveRecipe(".tar.gz", `demo = "bin/demo"`))
			m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t, tt.entry)))
			m.expectFailure([]string{"install", "demo"}, tt.want)
			m.expectNothingActive()
		})
	}
}

func TestInterruptedUnpackKeepsTheActiveVersionAndRecovers(t *testing.T) {
	for extension, archive := range tarArchivers {
		t.Run(extension, func(t *testing.T) {
			m := newMachine(t)
			m.addRecipe("demo", archiveRecipe(extension, `demo = "demo"`))
			version := func(v string) string {
				return archive(t,
					entry{name: "top/demo", mode: 0o755, content: script(v)},
					entry{name: "top/data", mode: 0o644, content: strings.Repeat(v, 10_000)},
				)
			}
			first := archiveRelease("1.0.0", extension, version("1.0.0"))
			m.publish(first)
			m.mustPunch("install", "demo")

			// The file ends early although its checksum is right, so that unpacking
			// stops after it has begun.
			whole := version("2.0.0")
			m.publish(first, archiveRelease("2.0.0", extension, whole[:len(whole)/2]))
			m.expectFailure([]string{"install", "demo"}, "unpacking", "unexpected EOF")
			m.expectPrints("demo", "1.0.0")
			m.expectListed("demo", "1.0.0")

			m.publish(first, archiveRelease("2.0.0", extension, whole))
			m.mustPunch("install", "demo")
			m.expectPrints("demo", "2.0.0")
			m.expectListed("demo", "2.0.0")
		})
	}
}

// The .xz format is made of parts whose length is a multiple of 4, so this also
// cuts the archive between them, where nothing looks amiss.
func TestArchiveCutShortIsNeverInstalledIncomplete(t *testing.T) {
	whole := xzTarball(t,
		entry{name: "top/demo", mode: 0o755, content: script("demo")},
		entry{name: "top/last", mode: 0o644, content: "x"},
	)
	m := newMachine(t)
	m.addRecipe("demo", archiveRecipe(".tar.xz", `demo = "demo"`))
	for length := 0; length < len(whole); length += 4 {
		m.publish(archiveRelease("1.0.0", ".tar.xz", whole[:length]))
		if m.punch("install", "demo").code != 0 {
			continue
		}
		if _, err := os.Stat(filepath.Join(m.app.Home, "packages", "demo", "1.0.0", "last")); err != nil {
			t.Fatalf("installed the first %d of %d bytes: %v", length, len(whole), err)
		}
		m.mustPunch("remove", "demo")
	}
}

// Some compressors write several streams, and nothing looks amiss between two of them.
func TestArchiveCutBetweenStreamsIsRejected(t *testing.T) {
	tar := plainTarball(t, []entry{
		{name: "top/demo", mode: 0o755, content: script("demo")},
		{name: "top/last", mode: 0o644, content: "x"},
	})
	const firstEntry = 1024 // its header and its padded content
	for extension, compress := range map[string]func(*testing.T, string) string{".tar.gz": gzipped, ".tar.bz2": bzipped} {
		t.Run(extension, func(t *testing.T) {
			first, rest := compress(t, tar[:firstEntry]), compress(t, tar[firstEntry:])
			m := newMachine(t)
			m.addRecipe("demo", archiveRecipe(extension, `demo = "demo"`))
			m.publish(archiveRelease("1.0.0", extension, first))
			m.expectFailure([]string{"install", "demo"}, "unpacking", "unexpected EOF")
			m.expectNothingActive()

			m.publish(archiveRelease("1.0.0", extension, first+rest))
			m.mustPunch("install", "demo")
			m.expectPrints("demo", "demo")
		})
	}
}

// The checksum of the content can come after the end of the tar archive in it.
func TestDamagedArchiveIsNeverInstalledAltered(t *testing.T) {
	want := script("the quick brown fox jumps over the lazy dog")
	for extension, archive := range archivers {
		t.Run(extension, func(t *testing.T) {
			t.Parallel()
			whole := archive(t, entry{name: "top/demo", mode: 0o755, content: want})
			m := newMachine(t)
			m.addRecipe("demo", archiveRecipe(extension, `demo = "demo"`))
			for i := range len(whole) {
				damaged := []byte(whole)
				damaged[i] ^= 1
				m.publish(archiveRelease("1.0.0", extension, string(damaged)))
				if m.punch("install", "demo").code != 0 {
					continue
				}
				got, err := os.ReadFile(filepath.Join(m.app.Home, "packages", "demo", "1.0.0", "demo"))
				if err != nil || string(got) != want {
					t.Fatalf("with byte %d of %d damaged, installed %q (err %v)", i, len(whole), got, err)
				}
				m.mustPunch("remove", "demo")
			}
		})
	}
}

func TestCompressedBareExecutable(t *testing.T) {
	tests := map[string]struct {
		compress func(*testing.T, string) string
		// checksumOffset is where the format keeps a checksum of the content.
		checksumOffset func(length int) int
	}{
		".gz":  {gzipped, func(length int) int { return length - 8 }},
		".bz2": {bzipped, func(int) int { return 10 }},
	}
	for extension, tt := range tests {
		t.Run(extension, func(t *testing.T) {
			compress := tt.compress
			m := newMachine(t)
			// The path of a bare executable is the Package's name.
			m.addRecipe("demo", archiveRecipe(extension, `hello = "demo"`))
			first := archiveRelease("1.0.0", extension, compress(t, script("1.0.0")))
			m.publish(first)
			m.mustPunch("install", "demo")
			m.expectPrints("hello", "1.0.0")

			whole := compress(t, script("2.0.0"))
			damaged := []byte(whole)
			damaged[tt.checksumOffset(len(damaged))] ^= 1
			bad := map[string]string{"empty": "", "not compressed": script("2.0.0"), "damaged": string(damaged)}
			for length := 1; length < len(whole); length++ {
				bad[fmt.Sprintf("first %d of %d bytes", length, len(whole))] = whole[:length]
			}
			for name, content := range bad {
				m.publish(first, archiveRelease("2.0.0", extension, content))
				if r := m.punch("install", "demo"); r.code == 0 || !strings.Contains(r.stderr, "unpacking demo-2.0.0"+extension) {
					t.Fatalf("%s: got exit code %d and %q, want a failure to unpack", name, r.code, r.stderr)
				}
				m.expectPrints("hello", "1.0.0")
				m.expectListed("demo", "1.0.0")
			}

			m.publish(first, archiveRelease("2.0.0", extension, whole))
			m.mustPunch("install", "demo")
			m.expectPrints("hello", "2.0.0")
			m.expectListed("demo", "2.0.0")
		})
	}
}

func TestDirectoryTreeIsDownloadedAgainOnlyWhenDamaged(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", archiveRecipe(".zip", `demo = "bin/demo"`))
	m.publish(archiveRelease("1.0.0", ".zip", zipball(t,
		entry{name: "top/bin/demo", mode: 0o755, content: treeCommand},
		entry{name: "top/share/greeting", mode: 0o644, content: "hello"},
	)))
	m.mustPunch("install", "demo")
	if r := m.mustPunch("install", "demo"); strings.Contains(r.stderr, "Downloading") {
		t.Error("downloaded an intact Package again")
	}
	greeting := filepath.Join(m.app.Home, "packages", "demo", "1.0.0", "share", "greeting")
	if err := os.Remove(greeting); err != nil {
		t.Fatal(err)
	}
	m.mustPunch("install", "demo")
	m.expectPrints("demo", "hello")
}

func TestFailedSwitchKeepsACommandWhosePathChanged(t *testing.T) {
	m := newMachine(t)
	oldRecipe, newRecipe := archiveRecipe(".zip", `demo = "demo"`), archiveRecipe(".zip", `demo = "bin/demo"`)
	first := archiveRelease("1.0.0", ".zip", zipball(t, entry{name: "top/demo", mode: 0o755, content: script("1.0.0")}))
	second := archiveRelease("2.0.0", ".zip", zipball(t, entry{name: "top/bin/demo", mode: 0o755, content: script("2.0.0")}))
	// Have both versions on disk, with the first one active.
	m.addRecipe("demo", newRecipe)
	m.publish(second)
	m.mustPunch("install", "demo")
	m.addRecipe("demo", oldRecipe)
	m.publish(first)
	m.mustPunch("install", "demo")

	dir := filepath.Join(m.app.Home, "packages", "demo")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	m.addRecipe("demo", newRecipe)
	m.publish(first, second)
	m.expectFailure([]string{"install", "demo"}, "permission denied")
	m.expectPrints("demo", "1.0.0")
	m.expectListed("demo", "1.0.0")
}
