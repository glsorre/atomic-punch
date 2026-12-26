package catalogue_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/sitetest"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

func TestNodeAndGoArePublishedWithTheirChecksums(t *testing.T) {
	site := func(version, file string, lts bool) sitetest.Release {
		return sitetest.Release{Version: version, LTS: lts, Files: []sitetest.File{{Name: file, Content: "hello"}}}
	}
	node := sitetest.StartNode(t, site("22.2.0", "node-v22.2.0-linux-x64.tar.gz", true))
	golang := sitetest.StartGo(t, site("1.27.4", "go1.27.4.linux-amd64.tar.gz", false))
	dir := t.TempDir()
	recipes := filepath.Join(dir, "recipes")
	if err := os.Mkdir(recipes, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"node", "go"} { // as shipped
		text, err := os.ReadFile(filepath.Join("../../catalogue", name+".toml"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(recipes, name+".toml"), text, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	client := upstream.Client{NodeURL: node.URL, GoURL: golang.URL}
	if err := catalogue.Publish(t.Context(), client, recipes, dir); err != nil {
		t.Fatal(err)
	}
	if n := node.Downloads() + golang.Downloads(); n != 0 {
		t.Errorf("downloaded %d files instead of using the published checksums", n)
	}
	text, err := os.ReadFile(filepath.Join(dir, "catalogue.json"))
	if err != nil {
		t.Fatal(err)
	}
	shared, err := catalogue.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	for name, version := range map[string]string{"node": "22.2.0", "go": "1.27.4"} {
		releases := shared.Packages[name].Releases
		if len(releases) != 1 || releases[0].Version != version {
			t.Errorf("got %s releases %+v, want %s", name, releases, version)
			continue
		}
		if got := releases[0].Files[recipe.LinuxX8664].SHA256; got != helloSHA256 {
			t.Errorf("got %s checksum %q, want %q", name, got, helloSHA256)
		}
		if releases[0].LTS != (name == "node") {
			t.Errorf("got LTS %t for %s", releases[0].LTS, name)
		}
	}
}
