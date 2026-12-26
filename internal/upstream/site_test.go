package upstream_test

import (
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/sitetest"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

// Checksums of "hello", the content used in these tests.
const (
	helloSHA256 = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	helloSHA512 = "9b71d224bd62f3785d96d46ad3ea3d73319bfbc2890caadae2dff72519673ca72323c3d99ba5c11d7c7acc6e14b8c5da0c4663475c2e5c3adef46f73bcdec043"
)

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
	dotnet = recipe.Recipe{Name: "dotnet", Site: recipe.DotnetSite, Files: map[recipe.Platform]string{
		recipe.MacOSARM64: "dotnet-sdk-osx-arm64.tar.gz",
		recipe.LinuxX8664: "dotnet-sdk-linux-x64.tar.gz",
	}}
	zig = recipe.Recipe{Name: "zig", Site: recipe.ZigSite, Files: map[recipe.Platform]string{
		recipe.MacOSARM64: "zig-aarch64-macos-{version}.tar.xz",
		recipe.LinuxX8664: "zig-x86_64-linux-{version}.tar.xz",
	}}
	rust = recipe.Recipe{Name: "rust", Site: recipe.RustSite, Files: map[recipe.Platform]string{
		recipe.MacOSARM64: "rust-{version}-aarch64-apple-darwin.tar.xz",
		recipe.LinuxX8664: "rust-{version}-x86_64-unknown-linux-gnu.tar.gz",
	}}
	python = recipe.Recipe{Name: "python", Site: recipe.PythonSite, Files: map[recipe.Platform]string{
		recipe.MacOSARM64: "cpython-{version}+*-aarch64-apple-darwin-install_only_stripped.tar.gz",
		recipe.LinuxX8664: "cpython-{version}+*-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz",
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

func dotnetRelease(version string, lts, endOfLife bool, files ...string) sitetest.Release {
	r := sitetest.Release{Version: version, LTS: lts, EndOfLife: endOfLife}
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

func TestDotnetReleasesAreTheSDKsOfEveryLine(t *testing.T) {
	const mac, linux = "dotnet-sdk-osx-arm64.tar.gz", "dotnet-sdk-linux-x64.tar.gz"
	server := sitetest.StartDotnet(t,
		dotnetRelease("10.0.405", true, false, "dotnet-sdk-osx-arm64.pkg", mac, linux),
		dotnetRelease("10.0.116", true, false, mac),
		dotnetRelease("11.0.101", false, false, mac),
		dotnetRelease("11.0.100-rc.3.26522.148", false, false, mac),
		dotnetRelease("9.0.321", false, true, linux),
		dotnetRelease("2.0.3", false, true), // has no files for any platform
	)
	client := upstream.Client{DotnetURL: server.URL}
	got, err := client.Releases(t.Context(), dotnet)
	if err != nil {
		t.Fatal(err)
	}
	expectVersions(t, versions(got), "11.0.101", "10.0.405", "10.0.116", "9.0.321")
	for i, want := range []struct{ lts, endOfLife bool }{{false, false}, {true, false}, {true, false}, {false, true}} {
		if got[i].LTS != want.lts || got[i].EndOfLife != want.endOfLife {
			t.Errorf("got LTS %t and EndOfLife %t for %s, want %+v", got[i].LTS, got[i].EndOfLife, got[i].Version, want)
		}
	}
	want := upstream.File{Name: mac, URL: server.URL + "/Sdk/10.0.405/" + mac, SHA512: helloSHA512}
	if file := got[1].Files[recipe.MacOSARM64]; file != want || len(got[1].Files) != 2 {
		t.Errorf("got files %+v, want %+v and the one for Linux", got[1].Files, want)
	}
}

func TestOneDotnetReleaseTakesARequestForItsLine(t *testing.T) {
	server := sitetest.StartDotnet(t, dotnetRelease("10.0.405", true, false, "dotnet-sdk-linux-x64.tar.gz"),
		dotnetRelease("10.0.100-rc.1", true, false, "dotnet-sdk-linux-x64.tar.gz"))
	client := upstream.Client{DotnetURL: server.URL}
	for version, want := range map[string]bool{"10.0.405": true, "10.0.100-rc.1": false, "10.0.999": false, "99.0.100": false, "10": false} {
		asked := server.Requests()
		r, ok, err := client.Release(t.Context(), dotnet, version)
		if err != nil || ok != want {
			t.Errorf("Release(%s) returned ok %t and error %v, want ok %t", version, ok, err, want)
		}
		if ok && (r.Version != version || !r.LTS) {
			t.Errorf("got %+v, want the LTS release %s", r, version)
		}
		if n := server.Requests() - asked; n > 1 {
			t.Errorf("asked %d times for %s, want at most once", n, version)
		}
	}
}

func TestDotnetFileWithoutAChecksumIsAnError(t *testing.T) {
	r := dotnetRelease("10.0.405", true, false, "dotnet-sdk-linux-x64.tar.gz")
	r.Files[0].NoChecksum = true
	client := upstream.Client{DotnetURL: sitetest.StartDotnet(t, r).URL}
	if _, err := client.Releases(t.Context(), dotnet); err == nil || !strings.Contains(err.Error(), "dotnet-sdk-linux-x64.tar.gz of 10.0.405") ||
		!strings.Contains(err.Error(), "line 10.0:") {
		t.Errorf("got error %v, want one naming the line and the file", err)
	}
}

func TestZigReleasesComeFromItsIndexWithoutTheDevelopmentBuild(t *testing.T) {
	release := func(version string, files ...string) sitetest.Release {
		r := sitetest.Release{Version: version}
		for _, name := range files {
			r.Files = append(r.Files, sitetest.File{Name: name, Content: "hello"})
		}
		return r
	}
	server := sitetest.StartZig(t,
		release("0.9.1", "zig-aarch64-macos-0.9.1.tar.xz"),
		release("0.17.1", "zig-0.17.1.tar.xz", "zig-aarch64-macos-0.17.1.tar.xz", "zig-x86_64-linux-0.17.1.tar.xz"),
		release("0.16.0", "zig-x86_64-linux-0.16.0.tar.xz"),
		release("0.1.1", "zig-0.1.1.tar.xz"), // has no files for any platform
	)
	client := upstream.Client{ZigURL: server.URL}
	got, err := client.Releases(t.Context(), zig)
	if err != nil {
		t.Fatal(err)
	}
	expectVersions(t, versions(got), "0.17.1", "0.16.0", "0.9.1")
	want := upstream.File{
		Name:   "zig-aarch64-macos-0.17.1.tar.xz",
		URL:    server.URL + "/0.17.1/zig-aarch64-macos-0.17.1.tar.xz",
		SHA256: helloSHA256,
	}
	if file := got[0].Files[recipe.MacOSARM64]; file != want || len(got[0].Files) != 2 {
		t.Errorf("got files %+v, want %+v and the one for Linux", got[0].Files, want)
	}
	for version, want := range map[string]bool{"0.16.0": true, "master": false, "99.0.0-dev.2015+515fccac4": false} {
		if _, ok, err := client.Release(t.Context(), zig, version); err != nil || ok != want {
			t.Errorf("Release(%s) returned ok %t and error %v, want ok %t", version, ok, err, want)
		}
	}
}

func rustRelease(version string) sitetest.Release {
	return sitetest.Release{Version: version, Files: []sitetest.File{
		{Name: "rust-" + version + "-aarch64-apple-darwin.tar.xz", Content: "hello"},
		{Name: "rust-" + version + "-x86_64-unknown-linux-gnu.tar.gz", Content: "hello"},
	}}
}

func TestRustReleasesAreTheStableOnes(t *testing.T) {
	server := sitetest.StartRust(t, rustRelease("1.99.1"), rustRelease("1.100.0"), rustRelease("1.102.0-beta.3"), rustRelease("1.8.0"))
	client := upstream.Client{RustURL: server.URL}
	got, err := client.Releases(t.Context(), rust)
	if err != nil {
		t.Fatal(err)
	}
	expectVersions(t, versions(got), "1.100.0", "1.99.1", "1.8.0")
	if n := server.Requests(); n != 1 {
		t.Errorf("asked %d times, want once: there are many manifests", n)
	}
	for version, want := range map[string]bool{"1.99.1": true, "1.99": false, "stable": false, "1.102.0-beta.3": false} {
		if _, ok, err := client.Release(t.Context(), rust, version); err != nil || ok != want {
			t.Errorf("Release(%s) returned ok %t and error %v, want ok %t", version, ok, err, want)
		}
	}
}

func TestRustFilesComeFromTheManifestOnRequest(t *testing.T) {
	onlyLinux := rustRelease("1.48.0")
	onlyLinux.Files = onlyLinux.Files[1:]
	broken := rustRelease("1.47.0")
	broken.Files[0].NoChecksum = true
	server := sitetest.StartRust(t, rustRelease("1.101.0"), onlyLinux, broken)
	client := upstream.Client{RustURL: server.URL}
	withChecksums := func(version string) (upstream.Release, error) {
		t.Helper()
		r, ok, err := client.Release(t.Context(), rust, version)
		if err != nil || !ok {
			t.Fatalf("got ok %t, error %v", ok, err)
		}
		return client.WithChecksums(t.Context(), rust, r)
	}

	r, err := withChecksums("1.101.0")
	if err != nil {
		t.Fatal(err)
	}
	for platform, name := range map[recipe.Platform]string{
		recipe.MacOSARM64: "rust-1.101.0-aarch64-apple-darwin.tar.xz",
		recipe.LinuxX8664: "rust-1.101.0-x86_64-unknown-linux-gnu.tar.gz",
	} {
		want := upstream.File{Name: name, URL: server.URL + "/dist/2026-12-24/" + name, SHA256: helloSHA256}
		if r.Files[platform] != want {
			t.Errorf("got file %+v, want %+v", r.Files[platform], want)
		}
	}
	asked := server.Requests()
	if _, err := client.WithChecksums(t.Context(), rust, r); err != nil || server.Requests() != asked {
		t.Errorf("asked again for checksums that were there (error %v)", err)
	}

	r, err = withChecksums("1.48.0")
	if _, ok := r.Files[recipe.MacOSARM64]; err != nil || ok || len(r.Files) != 1 {
		t.Errorf("got files %v and error %v, want only the one for Linux", r.Files, err)
	}
	if _, err := withChecksums("1.47.0"); err == nil || !strings.Contains(err.Error(), "rust-1.47.0-aarch64-apple-darwin.tar.xz") {
		t.Errorf("got error %v, want one naming the file without a checksum", err)
	}
}

// pythonBuild is a build with a file for each of the targets, such as
// "aarch64-apple-darwin-install_only_stripped.tar.gz".
func pythonBuild(version string, targets ...string) sitetest.Release {
	r := sitetest.Release{Version: version}
	for _, target := range targets {
		r.Files = append(r.Files, sitetest.File{Name: "cpython-" + version + "-" + target, Content: "hello"})
	}
	return r
}

func TestPythonReleasesAreTheNewestBuildOfEachStableVersion(t *testing.T) {
	const mac, linux = "aarch64-apple-darwin-install_only_stripped.tar.gz", "x86_64-unknown-linux-gnu-install_only_stripped.tar.gz"
	server := sitetest.StartPython(t,
		pythonBuild("3.16.0a3+20261215", mac, linux),
		pythonBuild("3.15.0rc3+20261003", mac, linux),
		pythonBuild("3.9.25+20251031", mac),
		// The index has the newest build first, but does not promise to.
		pythonBuild("3.14.11+20261211", mac, linux),
		pythonBuild("3.14.11+20261215", "aarch64-apple-darwin-debug-full.tar.zst", "aarch64-apple-darwin-freethreaded-install_only_stripped.tar.gz",
			"aarch64-apple-darwin-install_only.tar.gz", mac, "x86_64_v3-unknown-linux-gnu-install_only_stripped.tar.gz", linux),
		pythonBuild("3.14.11+20261210", mac, linux),
		// The newest build has no file for Linux.
		pythonBuild("3.10.22+20261009", mac),
		pythonBuild("3.10.22+20261003", mac, linux),
		pythonBuild("3.13.17+20261021", "aarch64-apple-darwin-freethreaded-install_only_stripped.tar.gz", "aarch64-apple-darwin-debug-full.tar.zst"),
	)
	client := upstream.Client{PythonURL: server.URL}
	got, err := client.Releases(t.Context(), python)
	if err != nil {
		t.Fatal(err)
	}
	expectVersions(t, versions(got), "3.14.11", "3.10.22", "3.9.25")
	want := upstream.File{
		Name:   "cpython-3.14.11+20261215-aarch64-apple-darwin-install_only_stripped.tar.gz",
		URL:    server.URL + "/download/20261215/cpython-3.14.11%2B20261215-aarch64-apple-darwin-install_only_stripped.tar.gz",
		SHA256: helloSHA256,
	}
	if file := got[0].Files[recipe.MacOSARM64]; file != want || len(got[0].Files) != 2 {
		t.Errorf("got files %+v, want %+v and the one for Linux", got[0].Files, want)
	}
	for platform, build := range map[recipe.Platform]string{recipe.MacOSARM64: "+20261009-", recipe.LinuxX8664: "+20261003-"} {
		if name := got[1].Files[platform].Name; !strings.Contains(name, build) {
			t.Errorf("got %q for %s, want the newest build that has a file for it", name, platform)
		}
	}
	for version, want := range map[string]bool{"3.9.25": true, "3.14.11+20261215": false, "3.15.0rc3": false, "3.13.17": false} {
		if _, ok, err := client.Release(t.Context(), python, version); err != nil || ok != want {
			t.Errorf("Release(%s) returned ok %t and error %v, want ok %t", version, ok, err, want)
		}
	}
}

func TestPythonFileWithoutAChecksumIsAnError(t *testing.T) {
	r := pythonBuild("3.14.11+20261215", "x86_64-unknown-linux-gnu-install_only_stripped.tar.gz")
	r.Files[0].NoChecksum = true
	client := upstream.Client{PythonURL: sitetest.StartPython(t, r).URL}
	if _, err := client.Releases(t.Context(), python); err == nil || !strings.Contains(err.Error(), r.Files[0].Name) {
		t.Errorf("got error %v, want one naming the file", err)
	}
}

func TestSiteFailureNamesTheSite(t *testing.T) {
	server := sitetest.StartGo(t)
	client := upstream.Client{NodeURL: server.URL + "/nosuch", GoURL: server.URL + "/nosuch", AdoptiumURL: server.URL + "/nosuch", DotnetURL: server.URL + "/nosuch", ZigURL: server.URL + "/nosuch", RustURL: server.URL + "/nosuch", PythonURL: server.URL + "/nosuch"}
	for site, r := range map[string]recipe.Recipe{"nodejs.org": node, "go.dev": golang, "adoptium.net": java, "dotnet.microsoft.com": dotnet, "ziglang.org": zig, "static.rust-lang.org": rust, "github.com/astral-sh/python-build-standalone": python} {
		if _, err := client.Releases(t.Context(), r); err == nil || !strings.Contains(err.Error(), site) {
			t.Errorf("got error %v, want one naming %s", err, site)
		}
	}
}
