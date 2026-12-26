package cli_test

import (
	"path/filepath"
	"testing"

	"github.com/glsorre/atomic-punch/internal/sitetest"
)

const zigRecipe = `
site = "ziglang.org"

[files]
macos-arm64 = "zig-aarch64-macos-{version}.tar.xz"
`

func zigRelease(t *testing.T, version string) sitetest.Release {
	t.Helper()
	top := "zig-aarch64-macos-" + version
	return sitetest.Release{Version: version, Files: []sitetest.File{{
		Name:    top + ".tar.xz",
		Content: xzTarball(t, entry{name: top + "/zig", mode: 0o755, content: script("zig " + version)}),
	}}}
}

func TestZigFollowsTheNewestReleaseUnlessALineIsAskedFor(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	site := sitetest.StartZig(t, zigRelease(t, "0.17.1"), zigRelease(t, "0.17.0"), zigRelease(t, "0.16.0"))
	m.app.ZigURL = site.URL
	writeFile(t, filepath.Join(m.recipes, "zig.toml"), zigRecipe)
	m.runJob()
	if n := site.Downloads(); n != 0 {
		t.Errorf("the job downloaded %d files instead of using the published checksums", n)
	}
	asked := site.Requests()
	for track, want := range map[string]string{"": "0.17.1", "@0.16": "0.16.0", "@0.17.0": "0.17.0"} {
		m.mustPunch("install", "zig"+track)
		m.expectListed("zig", want)
		m.expectPrints("zig", "zig "+want)
	}
	if n := site.Requests() - asked; n != 0 {
		t.Errorf("asked the Upstream %d times, want 0", n)
	}
	m.expectFailure([]string{"install", "zig@master"}, "master")
}
