package cli_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	manPage        = "man/man1/demo.1"
	bashCompletion = "bash-completion/completions/demo"
	zshCompletion  = "zsh/site-functions/_demo"
	fishCompletion = "fish/vendor_completions.d/demo.fish"
)

// bundledRecipe is for a Package that brings its own man pages and completions.
const bundledRecipe = `man = ["doc/*.1"]
` + demoArchive + `
[completions.demo]
bash = "complete/demo.bash"
zsh = "complete/demo.zsh"
fish = "complete/demo.fish"
`

const demoArchive = `
[github]
repo = "acme/demo"
tag = "v{version}"

[files]
macos-arm64 = "demo-{version}.tar.gz"

[commands]
demo = "demo"
`

func bundledEntries(version string) []entry {
	return []entry{
		{name: "top/demo", mode: 0o755, content: script(version)},
		{name: "top/doc/demo.1", mode: 0o644, content: "man " + version},
		{name: "top/complete/demo.bash", mode: 0o644, content: "bash " + version},
		{name: "top/complete/demo.zsh", mode: 0o644, content: "zsh " + version},
		{name: "top/complete/demo.fish", mode: 0o644, content: "fish " + version},
	}
}

func (m *machine) share(path string) string {
	return filepath.Join(m.app.Home, "share", path)
}

func (m *machine) expectShared(path, want string) {
	m.t.Helper()
	got, err := os.ReadFile(m.share(path))
	if err != nil || string(got) != want {
		m.t.Errorf("share/%s holds %q (err %v), want %q", path, got, err, want)
	}
}

func (m *machine) expectNotShared(path string) {
	m.t.Helper()
	if _, err := os.Lstat(m.share(path)); !os.IsNotExist(err) {
		m.t.Errorf("share/%s exists (err %v), want it absent", path, err)
	}
}

func TestBundledManPagesAndCompletionsAreLinked(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", bundledRecipe)
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t, append(bundledEntries("1.0.0"),
		entry{name: "top/doc/demo-extra.1", mode: 0o644, content: "extra"},
		entry{name: "top/doc/README", mode: 0o644},
	)...)))
	m.mustPunch("install", "demo")
	m.expectShared(manPage, "man 1.0.0")
	m.expectShared("man/man1/demo-extra.1", "extra")
	m.expectShared(bashCompletion, "bash 1.0.0")
	m.expectShared(zshCompletion, "zsh 1.0.0")
	m.expectShared(fishCompletion, "fish 1.0.0")

	// The next version has fewer pages.
	m.publish(archiveRelease("2.0.0", ".tar.gz", tarball(t, bundledEntries("2.0.0")...)))
	m.mustPunch("install", "demo")
	m.expectShared(manPage, "man 2.0.0")
	m.expectShared(zshCompletion, "zsh 2.0.0")
	m.expectNotShared("man/man1/demo-extra.1")
}

const generatingRecipe = demoArchive + `
[generate-completions]
demo = ["completion", "--shell={shell}"]
`

// generator is a program that prints its completions, and leaves a file at ran
// whenever it runs.
func generator(ran string) string {
	return "#!/bin/sh\ntouch '" + ran + "'\necho \"$# $1 $2\"\n"
}

func TestCompletionsAreGeneratedByThePackage(t *testing.T) {
	m := newMachine(t)
	ran := filepath.Join(t.TempDir(), "ran")
	m.addRecipe("demo", generatingRecipe)
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t, entry{name: "demo", mode: 0o755, content: generator(ran)})))
	m.mustPunch("install", "demo")
	m.expectShared(bashCompletion, "2 completion --shell=bash\n")
	m.expectShared(zshCompletion, "2 completion --shell=zsh\n")
	m.expectShared(fishCompletion, "2 completion --shell=fish\n")

	real, err := filepath.EvalSymlinks(m.share(zshCompletion))
	if err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(filepath.Join(m.app.Home, "packages", "demo", "1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(real, dir+"/") {
		t.Errorf("the generated file is %s, want it in the version directory %s", real, dir)
	}

	// The Package is complete, so installing it again changes nothing.
	if err := os.Remove(ran); err != nil {
		t.Fatal(err)
	}
	if r := m.mustPunch("install", "demo"); strings.Contains(r.stderr, "Downloading") {
		t.Error("downloaded an intact Package again")
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Errorf("generated the completions again (err %v)", err)
	}
}

func TestNothingRunsBeforeTheChecksumPasses(t *testing.T) {
	m := newMachine(t)
	ran := filepath.Join(t.TempDir(), "ran")
	m.addRecipe("demo", generatingRecipe)
	bad := archiveRelease("1.0.0", ".tar.gz", tarball(t, entry{name: "demo", mode: 0o755, content: generator(ran)}))
	bad.Files[0].Digest = "sha256:" + strings.Repeat("0", 64)
	m.publish(bad)
	m.expectFailure([]string{"install", "demo"}, "checksum")
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Errorf("ran a program that failed its checksum (err %v)", err)
	}
}

func TestFailedGenerationOnlyWarns(t *testing.T) {
	tests := map[string]struct{ program, want string }{
		"error":      {"#!/bin/sh\necho partial\necho no such option >&2\nexit 3\n", "no such option"},
		"no output":  {"#!/bin/sh\n", "printed nothing"},
		"cannot run": {"#!/nonexistent/interpreter\n", "no such file"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.addRecipe("demo", generatingRecipe)
			m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t, entry{name: "demo", mode: 0o755, content: tt.program})))
			r := m.mustPunch("install", "demo")
			for _, want := range []string{"Warning: ", "zsh completions for demo", tt.want} {
				if !strings.Contains(r.stderr, want) {
					t.Errorf("got %q, want a mention of %q", r.stderr, want)
				}
			}
			m.expectListed("demo", "1.0.0")
			m.expectNotShared(zshCompletion)
		})
	}
}

func TestInterruptWhileGeneratingStopsTheInstall(t *testing.T) {
	m := newMachine(t)
	started := filepath.Join(t.TempDir(), "started")
	m.addRecipe("demo", generatingRecipe)
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t,
		entry{name: "demo", mode: 0o755, content: "#!/bin/sh\ntouch '" + started + "'\nexec sleep 20\n"})))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				cancel()
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	m.app.Stdout, m.app.Stderr = io.Discard, io.Discard
	if code := m.app.Run(ctx, []string{"install", "demo"}); code == 0 {
		t.Error("install succeeded")
	}
	m.expectNothingActive()
}

func TestMissingBundledFilesOnlyWarn(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", bundledRecipe)
	entries := bundledEntries("1.0.0")
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t, entries[0], entries[2])))
	r := m.mustPunch("install", "demo")
	for _, want := range []string{"doc/*.1", "complete/demo.zsh", "complete/demo.fish"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("got %q, want a mention of %q", r.stderr, want)
		}
	}
	m.expectShared(bashCompletion, "bash 1.0.0")
	m.expectNotShared(manPage)
}

func TestManPageOfAnotherPackageIsKept(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", bundledRecipe)
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t, bundledEntries("1.0.0")...)))
	m.mustPunch("install", "demo")
	writeFile(t, m.share("man/man1/mine.1"), "mine")

	m.addRecipe("rival", strings.Replace("man = [\"*.1\"]\n"+demoArchive, `demo = "demo"`, `rival = "rival"`, 1))
	m.publish(archiveRelease("2.0.0", ".tar.gz", tarball(t,
		entry{name: "rival", mode: 0o755, content: script("rival")},
		entry{name: "demo.1", mode: 0o644, content: "rival"},
		entry{name: "mine.1", mode: 0o644, content: "rival"},
		entry{name: "rival.1", mode: 0o644, content: "rival"},
	)))
	r := m.mustPunch("install", "rival")
	if !strings.Contains(r.stderr, "already belongs to the Package demo") || !strings.Contains(r.stderr, "mine.1") {
		t.Errorf("got %q, want warnings about both pages", r.stderr)
	}
	m.expectShared(manPage, "man 1.0.0")
	m.expectShared("man/man1/mine.1", "mine")
	m.expectShared("man/man1/rival.1", "rival")
}

func TestUserIsToldTheShellSetupOnce(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	if r := m.mustPunch("install", "demo"); strings.Contains(r.stderr, "fpath") {
		t.Errorf("explained completions for a Package without any: %q", r.stderr)
	}
	m.addRecipe("demo", bundledRecipe)
	m.publish(archiveRelease("2.0.0", ".tar.gz", tarball(t, bundledEntries("2.0.0")...)))
	first, second, help := m.mustPunch("install", "demo"), m.mustPunch("install", "demo"), m.mustPunch("help")
	for _, want := range []string{
		"MANPATH", m.share("man"), "XDG_DATA_DIRS", "compinit",
		m.share("zsh/site-functions"), m.share("fish/vendor_completions.d"),
	} {
		if !strings.Contains(first.stderr, want) {
			t.Errorf("installing said %q, want a mention of %q", first.stderr, want)
		}
		if !strings.Contains(help.stdout, want) {
			t.Errorf("help said %q, want a mention of %q", help.stdout, want)
		}
	}
	if strings.Contains(second.stderr, "fpath") {
		t.Error("explained the shell setup again")
	}
}

func TestFailureToLinkManPagesOnlyWarns(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", bundledRecipe)
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t, bundledEntries("1.0.0")...)))
	if err := os.MkdirAll(m.share("man"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(m.share("man"), 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(m.share("man"), 0o755)
	if r := m.mustPunch("install", "demo"); !strings.Contains(r.stderr, "Warning: ") {
		t.Errorf("got %q, want a warning", r.stderr)
	}
	m.expectPrints("demo", "1.0.0")
	m.expectListed("demo", "1.0.0")
}
