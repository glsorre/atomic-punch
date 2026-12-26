package upstream_test

import (
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/sitetest"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

const helloSHA256 = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"

var (
	node = recipe.Recipe{Name: "node", Site: recipe.NodeSite, Files: map[recipe.Platform]string{
		recipe.MacOSARM64: "node-v{version}-darwin-arm64.tar.gz",
		recipe.LinuxX8664: "node-v{version}-linux-x64.tar.gz",
	}}
	golang = recipe.Recipe{Name: "go", Site: recipe.GoSite, Files: map[recipe.Platform]string{
		recipe.MacOSARM64: "go{version}.darwin-arm64.tar.gz",
	}}
	java = recipe.Recipe{Name: "java", Site: recipe.AdoptiumSite, Files: map[recipe.Platform]string{
		recipe.MacOSARM64: "OpenJDK*-jdk_aarch64_mac_hotspot_{version}_*.tar.gz",
		recipe.LinuxX8664: "OpenJDK*-jdk_x64_linux_hotspot_{version}_*.tar.gz",
	}}
)

func nodeRelease(version string, lts bool) sitetest.Release {
	return sitetest.Release{Version: version, LTS: lts, Files: []sitetest.File{
		{Name: "node-v" + version + "-linux-x64.tar.gz", Content: "hello"},
	}}
}

func goRelease(version string) sitetest.Release {
	return sitetest.Release{Version: version, Files: []sitetest.File{
		{Name: "go" + version + ".darwin-arm64.tar.gz", Content: "hello"},
	}}
}

func javaRelease(version string, lts bool, files ...string) sitetest.Release {
	r := sitetest.Release{Version: version, LTS: lts}
	for _, name := range files {
		r.Files = append(r.Files, sitetest.File{Name: name, Content: "hello"})
	}
	return r
}

func versions(releases []upstream.Release) []string {
	var versions []string
	for _, r := range releases {
		versions = append(versions, r.Version)
	}
	return versions
}

func TestNodeReleasesComeFromItsIndex(t *testing.T) {
	server := sitetest.StartNode(t,
		nodeRelease("27.0.0-alpha.0.5.0", false),
		nodeRelease("20.9.0", true),
		nodeRelease("23.1.0", false),
		sitetest.Release{Version: "0.1.14"}, // has no files for any platform
		nodeRelease("22.2.0", true),
	)
	client := upstream.Client{NodeURL: server.URL}
	got, err := client.Releases(t.Context(), node)
	if err != nil {
		t.Fatal(err)
	}
	expectVersions(t, versions(got), "23.1.0", "22.2.0", "20.9.0")
	if got[0].LTS || !got[1].LTS {
		t.Errorf("got LTS %t for 23.1.0 and %t for 22.2.0, want false and true", got[0].LTS, got[1].LTS)
	}
	if _, ok := got[0].Files[recipe.MacOSARM64]; ok || len(got[0].Files) != 1 {
		t.Errorf("got files %v, want only the one for Linux", got[0].Files)
	}
	if want := server.URL + "/v23.1.0/node-v23.1.0-linux-x64.tar.gz"; got[0].Files[recipe.LinuxX8664].URL != want {
		t.Errorf("got URL %q, want %q", got[0].Files[recipe.LinuxX8664].URL, want)
	}
}

func TestNodeChecksumsAreAddedOnRequest(t *testing.T) {
	broken := nodeRelease("21.0.0", false)
	broken.Files[0].NoChecksum = true
	server := sitetest.StartNode(t, nodeRelease("22.2.0", true), broken)
	client := upstream.Client{NodeURL: server.URL}
	r, ok, err := client.Release(t.Context(), node, "22.2.0")
	if err != nil || !ok {
		t.Fatalf("got ok %t, error %v", ok, err)
	}
	if r, err = client.WithChecksums(t.Context(), node, r); err != nil {
		t.Fatal(err)
	}
	if got := r.Files[recipe.LinuxX8664].SHA256; got != helloSHA256 {
		t.Errorf("got checksum %q, want %q", got, helloSHA256)
	}
	asked := server.Requests()
	if _, err := client.WithChecksums(t.Context(), node, r); err != nil || server.Requests() != asked {
		t.Errorf("asked again for checksums that were there (error %v)", err)
	}

	// Node lists every file, so a missing one must not pass for unpublished.
	r, _, _ = client.Release(t.Context(), node, "21.0.0")
	if _, err := client.WithChecksums(t.Context(), node, r); err == nil || !strings.Contains(err.Error(), "node-v21.0.0-linux-x64.tar.gz") {
		t.Errorf("got error %v, want one naming the file", err)
	}
}

func TestGoReleasesComeFromItsIndexWithChecksums(t *testing.T) {
	server := sitetest.StartGo(t, goRelease("1.28rc1"), goRelease("1.9.7"), goRelease("1.27.4"), goRelease("1.20"))
	client := upstream.Client{GoURL: server.URL}
	got, err := client.Releases(t.Context(), golang)
	if err != nil {
		t.Fatal(err)
	}
	expectVersions(t, versions(got), "1.27.4", "1.20", "1.9.7")
	want := upstream.File{
		Name:   "go1.27.4.darwin-arm64.tar.gz",
		URL:    server.URL + "/go1.27.4.darwin-arm64.tar.gz",
		SHA256: helloSHA256,
	}
	if file := got[0].Files[recipe.MacOSARM64]; file != want {
		t.Errorf("got file %+v, want %+v", file, want)
	}
	for version, want := range map[string]bool{"1.20": true, "1.28rc1": false, "1.99.0": false} {
		if _, ok, err := client.Release(t.Context(), golang, version); err != nil || ok != want {
			t.Errorf("Release(%s) returned ok %t and error %v, want ok %t", version, ok, err, want)
		}
	}
}

func TestJavaReleasesHaveNoBuildNumber(t *testing.T) {
	server := sitetest.StartAdoptium(t,
		// One release can be listed in parts.
		javaRelease("27.0.1.0.2+1", false, "OpenJDK27U-jdk_aarch64_mac_hotspot_27.0.1.0.2_1.tar.gz"),
		javaRelease("27.0.1.0.2+1", false, "OpenJDK27U-jdk_x64_linux_hotspot_27.0.1.0.2_1.tar.gz"),
		javaRelease("25.0.5.1+2", true, "OpenJDK25U-jdk_aarch64_mac_hotspot_25.0.5.1_2.tar.gz",
			"OpenJDK25U-jdk_x64_alpine-linux_hotspot_25.0.5.1_2.tar.gz"),
		javaRelease("25.0.5+8", true, "OpenJDK25U-jdk_aarch64_mac_hotspot_25.0.5_8.tar.gz"),
		javaRelease("24.0.1+9.1", false), // has no files for any platform
		// The newest build of a version comes first.
		javaRelease("22.0.1+8", false, "OpenJDK22U-jdk_aarch64_mac_hotspot_22.0.1_8.tar.gz"),
		javaRelease("22.0.1+1", false, "OpenJDK22U-jdk_aarch64_mac_hotspot_22.0.1_1.tar.gz"),
		javaRelease("17+35", true, "OpenJDK17-jdk_x64_linux_hotspot_17_35.tar.gz"),
		javaRelease("8u514-b01", true, "OpenJDK8U-jdk_x64_linux_hotspot_8u514b01.tar.gz"),
	)
	client := upstream.Client{AdoptiumURL: server.URL}
	got, err := client.Releases(t.Context(), java)
	if err != nil {
		t.Fatal(err)
	}
	expectVersions(t, versions(got), "27.0.1.0.2", "25.0.5.1", "25.0.5", "22.0.1", "17")
	for i, want := range []bool{false, true, true, false, true} {
		if got[i].LTS != want {
			t.Errorf("got LTS %t for %s, want %t", got[i].LTS, got[i].Version, want)
		}
	}
	if len(got[0].Files) != 2 {
		t.Errorf("got files %v for 27.0.1.0.2, want both parts", got[0].Files)
	}
	want := upstream.File{
		Name:   "OpenJDK25U-jdk_aarch64_mac_hotspot_25.0.5.1_2.tar.gz",
		URL:    server.URL + "/OpenJDK25U-jdk_aarch64_mac_hotspot_25.0.5.1_2.tar.gz",
		SHA256: helloSHA256,
	}
	if file := got[1].Files[recipe.MacOSARM64]; file != want || len(got[1].Files) != 1 {
		t.Errorf("got files %+v, want only %+v", got[1].Files, want)
	}
	if name := got[3].Files[recipe.MacOSARM64].Name; !strings.HasSuffix(name, "22.0.1_8.tar.gz") {
		t.Errorf("got %s, want the newest build", name)
	}
	if _, ok, err := client.Release(t.Context(), java, "25.0.5"); err != nil || !ok {
		t.Errorf("Release(25.0.5) returned ok %t and error %v", ok, err)
	}
}

func TestSiteFailureNamesTheSite(t *testing.T) {
	server := sitetest.StartGo(t)
	client := upstream.Client{NodeURL: server.URL + "/nosuch", GoURL: server.URL + "/nosuch", AdoptiumURL: server.URL + "/nosuch"}
	for site, r := range map[string]recipe.Recipe{"nodejs.org": node, "go.dev": golang, "adoptium.net": java} {
		if _, err := client.Releases(t.Context(), r); err == nil || !strings.Contains(err.Error(), site) {
			t.Errorf("got error %v, want one naming %s", err, site)
		}
	}
}
