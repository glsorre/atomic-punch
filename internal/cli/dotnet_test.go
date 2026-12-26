package cli_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/sitetest"
)

const dotnetRecipe = `
site = "dotnet.microsoft.com"

[files]
macos-arm64 = "dotnet-sdk-osx-arm64.tar.gz"
`

// sdk is a release of the .NET SDK, whose archive has no top directory.
func sdk(t *testing.T, version string, lts bool) sitetest.Release {
	t.Helper()
	return sitetest.Release{Version: version, LTS: lts, Files: []sitetest.File{{
		Name: "dotnet-sdk-osx-arm64.tar.gz",
		Content: tarball(t, entry{name: "./dotnet", mode: 0o755, content: script("dotnet " + version)},
			entry{name: "./sdk/" + version + "/dotnet.dll", mode: 0o644}),
	}}}
}

func newDotnetMachine(t *testing.T, releases ...sitetest.Release) (*sharedMachine, *sitetest.Server) {
	t.Helper()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	site := sitetest.StartDotnet(t, releases...)
	m.app.DotnetURL = site.URL
	writeFile(t, filepath.Join(m.recipes, "dotnet.toml"), dotnetRecipe)
	m.runJob()
	return m, site
}

func TestDotnetFollowsTheNewestLTSUnlessALineIsAskedFor(t *testing.T) {
	m, site := newDotnetMachine(t, sdk(t, "11.0.101", false), sdk(t, "10.0.405", true), sdk(t, "10.0.116", true))
	asked := site.Requests()
	for track, want := range map[string]string{"": "10.0.405", "@11": "11.0.101", "@10": "10.0.405"} {
		m.mustPunch("install", "dotnet"+track)
		m.expectListed("dotnet", want)
		m.expectPrints("dotnet", "dotnet "+want)
	}
	if n := site.Requests() - asked; n != 0 {
		t.Errorf("asked the Upstream %d times, want 0", n)
	}
}

func TestDotnetOutsideTheHistoryIsVerifiedWithItsSHA512(t *testing.T) {
	old := sdk(t, "9.0.321", false)
	old.EndOfLife = true
	bad := sdk(t, "10.0.115", true)
	bad.Files[0].SHA512 = "abcd"
	m, _ := newDotnetMachine(t, sdk(t, "10.0.405", true), sdk(t, "10.0.116", true), bad, old)
	for _, want := range []string{"10.0.116", "9.0.321"} {
		track := strings.TrimSuffix(want, ".0.321") // the old one by its line
		if r := m.mustPunch("install", "dotnet@"+track); strings.Contains(r.stderr, "Warning") {
			t.Errorf("warned although the file was verified: %q", r.stderr)
		}
		m.expectPrints("dotnet", "dotnet "+want)
	}
	m.expectFailure([]string{"install", "dotnet@10.0.115"}, "checksum mismatch", "SHA-512 abcd")
	m.expectListed("dotnet", "9.0.321")
}
