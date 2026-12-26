package cli_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/sitetest"
)

// fakeNPM does what matters here of "npm install -g <name>": it installs a
// program called <name> below the prefix in its built-in configuration.
const fakeNPM = `#!/bin/sh
npm=$(dirname "$(dirname "$(readlink -f "$0")")")
prefix=$(sed -n 's/^prefix = "\(.*\)"$/\1/p' "$npm/npmrc")
mkdir -p "$prefix/lib/node_modules/$3" "$prefix/bin"
printf '#!/usr/bin/env node\n' > "$prefix/lib/node_modules/$3/cli.js"
chmod +x "$prefix/lib/node_modules/$3/cli.js"
ln -s "../lib/node_modules/$3/cli.js" "$prefix/bin/$(basename "$3")"
`

// nodeRelease has the layout of the real archives. Its node prints its version
// and the program it runs.
func nodeRelease(t *testing.T, version string, lts bool) sitetest.Release {
	t.Helper()
	top := "node-v" + version + "-darwin-arm64"
	return sitetest.Release{Version: version, LTS: lts, Files: []sitetest.File{{
		Name: top + ".tar.gz",
		Content: tarball(t,
			entry{name: top + "/bin/node", mode: 0o755, content: "#!/bin/sh\necho " + version + " ${1:+$(basename \"$1\")}\n"},
			entry{name: top + "/lib/node_modules/npm/bin/npm-cli.js", mode: 0o755, content: fakeNPM},
			entry{name: top + "/lib/node_modules/npm/bin/npx-cli.js", mode: 0o755, content: fakeNPM},
			entry{name: top + "/bin/npm", link: "../lib/node_modules/npm/bin/npm-cli.js"},
			entry{name: top + "/bin/npx", link: "../lib/node_modules/npm/bin/npx-cli.js"},
			entry{name: top + "/lib/node_modules/npm/man/man1/npm.1", mode: 0o644, content: "npm"},
			entry{name: top + "/share/man/man1/node.1", mode: 0o644, content: "node"},
		),
	}}}
}

// newNodeMachine has the shipped Recipe for Node and the given releases.
func newNodeMachine(t *testing.T, releases ...sitetest.Release) (*machine, *sitetest.Server) {
	t.Helper()
	m := newMachine(t)
	m.addRecipe("node", readFile(t, "../../catalogue/node.toml"))
	site := sitetest.StartNode(t, releases...)
	m.app.NodeURL = site.URL
	return m, site
}

func TestNodeFollowsTheNewestLTSUnlessALineIsAskedFor(t *testing.T) {
	m, site := newNodeMachine(t, nodeRelease(t, "23.1.0", false), nodeRelease(t, "22.3.0", true), nodeRelease(t, "22.2.0", true))
	if r := m.mustPunch("install", "node"); strings.Contains(r.stderr, "Warning") {
		t.Errorf("warned %q", r.stderr)
	}
	m.expectListed("node", "22.3.0")
	m.expectPrints("node", "22.3.0")
	m.mustPunch("install", "node@23")
	m.expectListed("node", "23.1.0")

	site.SetReleases(nodeRelease(t, "24.0.0", false), nodeRelease(t, "23.2.0", false), nodeRelease(t, "22.4.0", true))
	m.mustPunch("upgrade")
	m.expectListed("node", "23.2.0")
	m.mustPunch("install", "node")
	m.expectListed("node", "22.4.0")
	m.mustPunch("upgrade")
	m.expectListed("node", "22.4.0")
}

func TestNodeLeavesANonLTSLineOnceTheTrackIsLatest(t *testing.T) {
	m, site := newNodeMachine(t, nodeRelease(t, "23.1.0", false), nodeRelease(t, "22.3.0", true))
	m.mustPunch("install", "node@23")
	writeFile(t, m.wantedList(), "[packages]\nnode = \"latest\"\n")
	m.mustPunch("sync")
	m.expectListed("node", "22.3.0")

	// A Rollback still holds until there is something newer.
	m.mustPunch("rollback", "node")
	m.mustPunch("upgrade")
	m.expectListed("node", "23.1.0")
	site.SetReleases(nodeRelease(t, "23.1.0", false), nodeRelease(t, "22.4.0", true))
	m.mustPunch("upgrade")
	m.expectListed("node", "22.4.0")
}

func TestSharedCatalogueTellsTheNewestLTS(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	site := sitetest.StartNode(t, nodeRelease(t, "23.1.0", false), nodeRelease(t, "22.3.0", true))
	m.app.NodeURL = site.URL
	writeFile(t, filepath.Join(m.recipes, "node.toml"), readFile(t, "../../catalogue/node.toml"))
	m.runJob()
	asked := site.Requests()
	if r := m.mustPunch("search", "node"); !strings.Contains(r.stdout, "22.3.0") {
		t.Errorf("search printed %q, want the version that install would pick", r.stdout)
	}
	m.mustPunch("install", "node")
	m.expectListed("node", "22.3.0")
	if n := site.Requests() - asked; n != 0 {
		t.Errorf("asked the Upstream %d times, want 0", n)
	}
}

func TestGoInstallsFromItsOwnSite(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("go", readFile(t, "../../catalogue/go.toml"))
	release := func(version string) sitetest.Release {
		return sitetest.Release{Version: version, Files: []sitetest.File{{
			Name: "go" + version + ".darwin-arm64.tar.gz",
			Content: tarball(t,
				entry{name: "go/bin/go", mode: 0o755, content: script("go " + version)},
				entry{name: "go/bin/gofmt", mode: 0o755, content: script("gofmt " + version)},
			),
		}}}
	}
	m.app.GoURL = sitetest.StartGo(t, release("1.28rc1"), release("1.27.4"), release("1.26.8"), release("1.20")).URL
	m.mustPunch("install", "go")
	m.expectPrints("go", "go 1.27.4")
	m.expectPrints("gofmt", "gofmt 1.27.4")
	m.mustPunch("install", "go@1.20")
	m.expectPrints("go", "go 1.20")
}
