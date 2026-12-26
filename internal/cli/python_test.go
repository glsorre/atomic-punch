package cli_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/glsorre/atomic-punch/internal/sitetest"
)

const pythonRecipe = `
site = "github.com/astral-sh/python-build-standalone"

[files]
macos-arm64 = "cpython-{version}+*-aarch64-apple-darwin-install_only_stripped.tar.gz"

[commands]
python3 = "bin/python3"
python = "bin/python"
`

// pythonBuild is a build of a version, such as "3.14.11+20261215", that prints it. As
// in the real ones, the commands are links.
func pythonBuild(t *testing.T, version string) sitetest.Release {
	t.Helper()
	return sitetest.Release{Version: version, Files: []sitetest.File{{
		Name: "cpython-" + version + "-aarch64-apple-darwin-install_only_stripped.tar.gz",
		Content: tarball(t,
			entry{name: "python/bin/python3.x", mode: 0o755, content: script("python " + version)},
			entry{name: "python/bin/python3", link: "python3.x"},
			entry{name: "python/bin/python", link: "python3.x"},
			entry{name: "python/bin/pip", mode: 0o755, content: script("pip")},
		),
	}}}
}

func TestPythonFollowsTheNewestReleaseUnlessALineIsAskedFor(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	site := sitetest.StartPython(t, pythonBuild(t, "3.16.0a3+20261215"), pythonBuild(t, "3.15.3+20261215"), pythonBuild(t, "3.15.3+20261211"),
		pythonBuild(t, "3.12.16+20261215"), pythonBuild(t, "3.12.15+20261021"))
	m.app.PythonURL = site.URL
	writeFile(t, filepath.Join(m.recipes, "python.toml"), pythonRecipe)
	m.runJob()
	asked := site.Requests()
	for _, tt := range []struct{ track, version, build string }{
		{"", "3.15.3", "3.15.3+20261215"}, {"@3.12", "3.12.16", "3.12.16+20261215"}, {"@3.12.15", "3.12.15", "3.12.15+20261021"},
	} {
		m.mustPunch("install", "python"+tt.track)
		m.expectListed("python", tt.version)
		m.expectPrints("python3", "python "+tt.build)
		m.expectPrints("python", "python "+tt.build)
	}
	if n := site.Requests() - asked; n != 0 {
		t.Errorf("asked the Upstream %d times, want 0", n)
	}
	if _, err := os.Lstat(filepath.Join(m.app.Home, "bin", "pip")); err == nil {
		t.Error("pip was linked, though the Recipe leaves it out")
	}
	m.expectFailure([]string{"install", "python@3.16"}, "3.16")
}
