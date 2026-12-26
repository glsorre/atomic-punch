package cli_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/sitetest"
)

const rustRecipe = `
site = "static.rust-lang.org"
merge = ["rustc", "rust-std-*"]

[files]
macos-arm64 = "rust-{version}-aarch64-apple-darwin.tar.xz"
linux-arm64 = "rust-{version}-aarch64-unknown-linux-gnu.tar.xz"

[commands]
rustc = "bin/rustc"
`

// rustRelease has a rustc that prints its standard library.
func rustRelease(t *testing.T, version string, targets ...string) sitetest.Release {
	t.Helper()
	r := sitetest.Release{Version: version}
	for _, target := range targets {
		top := "rust-" + version + "-" + target
		r.Files = append(r.Files, sitetest.File{Name: top + ".tar.xz", Content: xzTarball(t,
			entry{name: top + "/rustc/bin/rustc", mode: 0o755, content: treeCommand},
			entry{name: top + "/rust-std-" + target + "/share/greeting", mode: 0o644, content: "std " + version},
			entry{name: top + "/rust-docs/share/doc/index.html", mode: 0o644},
		)})
	}
	return r
}

func TestRustFollowsTheNewestReleaseUnlessALineIsAskedFor(t *testing.T) {
	const mac, linux = "aarch64-apple-darwin", "aarch64-unknown-linux-gnu"
	m := newSharedMachine(t, demoRelease("1.0.0"))
	site := sitetest.StartRust(t, rustRelease(t, "1.100.1", mac, linux), rustRelease(t, "1.100.0", mac, linux),
		rustRelease(t, "1.99.1", mac, linux), rustRelease(t, "1.48.0", linux), rustRelease(t, "1.102.0-beta.1", mac, linux))
	m.app.RustURL = site.URL
	writeFile(t, filepath.Join(m.recipes, "rust.toml"), rustRecipe)
	m.runJob()
	if n := site.Downloads(); n != 0 {
		t.Errorf("the job downloaded %d files instead of using the published checksums", n)
	}
	asked := site.Requests()
	for track, want := range map[string]string{"": "1.100.1", "@1.99": "1.99.1", "@1.100.0": "1.100.0"} {
		m.mustPunch("install", "rust"+track)
		m.expectListed("rust", want)
		m.expectPrints("rustc", "std "+want)
	}
	m.expectFailure([]string{"install", "rust@1.48"}, "rust 1.48.0 has no build for macos-arm64")
	if n := site.Requests() - asked; n != 0 {
		t.Errorf("asked the Upstream %d times, want 0", n)
	}
	for _, unstable := range []string{"nightly", "beta", "1.102.0-beta.1"} {
		m.expectFailure([]string{"install", "rust@" + unstable}, unstable)
	}
}

func TestRustOfAPersonalCatalogueComesFromItsManifest(t *testing.T) {
	m := newMachine(t)
	site := sitetest.StartRust(t, rustRelease(t, "1.101.0", "aarch64-apple-darwin"))
	m.app.RustURL = site.URL
	m.addRecipe("rust", rustRecipe)
	if r := m.mustPunch("install", "rust"); strings.Contains(r.stderr, "Warning") {
		t.Errorf("warned although the manifest has a checksum: %q", r.stderr)
	}
	m.expectPrints("rustc", "std 1.101.0")

	m.app.Platform = recipe.LinuxARM64 // for which the manifest has no file
	m.expectFailure([]string{"install", "rust"}, "rust 1.101.0 has no build for linux-arm64")
}
