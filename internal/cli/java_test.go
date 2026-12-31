package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/sitetest"
)

func TestARootMakesADirectoryOfTheArchiveThePackage(t *testing.T) {
	m := newMachine(t)
	text := archiveRecipe(".tar.gz", "demo = \"bin/demo\"\n")
	m.addRecipe("demo", text+"[roots]\nmacos-arm64 = \"Contents/Home\"\n")
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t,
		entry{name: "demo-1/Contents/Info.plist", mode: 0o644, content: "outside the root"},
		entry{name: "demo-1/Contents/Home/bin/demo", mode: 0o755, content: script("demo 1.0.0")},
	)))
	m.mustPunch("install", "demo")
	m.expectDemoPrints("demo 1.0.0")
	current := filepath.Join(m.app.Home, "packages", "demo", "current")
	if _, err := os.Stat(filepath.Join(current, "bin", "demo")); err != nil {
		t.Errorf("the root is not the Package's directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(current, "Contents")); err == nil {
		t.Error("what is outside the root was kept")
	}
}

func TestARootAppliesOnlyToItsPlatform(t *testing.T) {
	m := newMachine(t)
	m.app.Platform = recipe.LinuxARM64
	m.addRecipe("demo", strings.Replace(archiveRecipe(".tar.gz", "demo = \"bin/demo\"\n"), "[files]",
		"[files]\nlinux-arm64 = \"demo-{version}.tar.gz\"", 1)+"[roots]\nmacos-arm64 = \"Contents/Home\"\n")
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t,
		entry{name: "demo-1/bin/demo", mode: 0o755, content: script("demo 1.0.0")})))
	m.mustPunch("install", "demo")
	m.expectDemoPrints("demo 1.0.0")
}

func TestACommandCanBeElsewhereOnAPlatform(t *testing.T) {
	for platform, path := range map[recipe.Platform]string{recipe.MacOSARM64: "Demo.app/demo", recipe.LinuxARM64: "demo"} {
		t.Run(string(platform), func(t *testing.T) {
			m := newMachine(t)
			m.app.Platform = platform
			m.addRecipe("demo", strings.Replace(archiveRecipe(".tar.gz", "demo = \"demo\"\n"), "[files]",
				"[files]\nlinux-arm64 = \"demo-{version}.tar.gz\"", 1)+"[platform-commands.macos-arm64]\ndemo = \"Demo.app/demo\"\n")
			m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t,
				entry{name: "demo-1/README", mode: 0o644, content: "beside the app"},
				entry{name: "demo-1/" + path, mode: 0o755, content: script("demo 1.0.0")})))
			m.mustPunch("install", "demo")
			m.expectDemoPrints("demo 1.0.0")
		})
	}
}

func TestAnUnusableRootIsRejected(t *testing.T) {
	demo := entry{name: "demo-1/real/bin/demo", mode: 0o755, content: script("demo 1.0.0")}
	tests := map[string]struct {
		entries []entry
		wantErr string
	}{
		"missing":                   {[]entry{demo}, "no directory Contents/Home"},
		"a link":                    {[]entry{demo, {name: "demo-1/Contents/Home", link: "../real"}}, "no directory Contents/Home"},
		"below a link that escapes": {[]entry{demo, {name: "demo-1/Contents", link: "../.."}}, "symlink"},
		"with a link that leaves it": {[]entry{
			{name: "demo-1/Contents/Home/bin/demo", mode: 0o755, content: script("demo 1.0.0")},
			{name: "demo-1/Contents/Home/up", link: "../Info.plist"},
			{name: "demo-1/Contents/Info.plist", mode: 0o644},
		}, "symlink"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.addRecipe("demo", archiveRecipe(".tar.gz", "demo = \"bin/demo\"\n")+"[roots]\nmacos-arm64 = \"Contents/Home\"\n")
			m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t, tt.entries...)))
			m.expectFailure([]string{"install", "demo"}, tt.wantErr)
		})
	}
}

const javaRecipe = `
site = "adoptium.net"

[files]
macos-arm64 = "OpenJDK*-jdk_aarch64_mac_hotspot_{version}_*.tar.gz"

[roots]
macos-arm64 = "Contents/Home"

[commands]
java = "bin/java"
`

func javaRelease(t *testing.T, version, build string, lts bool) sitetest.Release {
	t.Helper()
	major, _, _ := strings.Cut(version, ".")
	return sitetest.Release{Version: version + "+" + build, LTS: lts, Files: []sitetest.File{{
		Name: "OpenJDK" + major + "U-jdk_aarch64_mac_hotspot_" + version + "_" + build + ".tar.gz",
		Content: tarball(t, entry{name: "jdk-" + version + "+" + build + "/Contents/Home/bin/java", mode: 0o755,
			content: script("java " + version)}),
	}}}
}

func TestJavaFollowsTheNewestLTSUnlessALineIsAskedFor(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	site := sitetest.StartAdoptium(t, javaRelease(t, "27.0.1.1", "4", false), javaRelease(t, "25.0.5", "8", true),
		javaRelease(t, "25", "36", true), javaRelease(t, "21.0.13.1", "2", true), javaRelease(t, "21.0.13", "9", true))
	m.app.AdoptiumURL = site.URL
	writeFile(t, filepath.Join(m.recipes, "java.toml"), javaRecipe)
	m.runJob()
	if n := site.Downloads(); n != 0 {
		t.Errorf("the job downloaded %d files instead of using the published checksums", n)
	}
	asked := site.Requests()
	for track, want := range map[string]string{"": "25.0.5", "@27": "27.0.1.1", "@21": "21.0.13.1", "@25.0.5": "25.0.5"} {
		m.mustPunch("install", "java"+track)
		m.expectListed("java", want)
		m.expectPrints("java", "java "+want)
	}
	if n := site.Requests() - asked; n != 0 {
		t.Errorf("asked the Upstream %d times, want 0", n)
	}

	m.mustPunch("install", "java")
	javaHome := filepath.Join(m.app.Home, "packages", "java", "current") // as users set it
	site.SetReleases(javaRelease(t, "28", "30", false), javaRelease(t, "25.0.5.1", "2", true), javaRelease(t, "25.0.5", "8", true))
	m.runJob()
	m.mustPunch("upgrade", "--refresh")
	m.expectListed("java", "25.0.5.1")
	if text := readFile(t, filepath.Join(javaHome, "bin", "java")); !strings.Contains(text, "25.0.5.1") {
		t.Errorf("JAVA_HOME has %q after the upgrade, want 25.0.5.1", text)
	}
}
