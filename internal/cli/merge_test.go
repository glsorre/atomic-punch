package cli_test

import (
	"os"
	"path/filepath"
	"testing"
)

const mergingRecipe = "merge = [\"program\", \"data-*\"]\n"

func TestMergedDirectoriesBecomeThePackage(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", mergingRecipe+archiveRecipe(".tar.gz", `demo = "bin/demo"`))
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t,
		entry{name: "demo-1/README", mode: 0o644},
		entry{name: "demo-1/program/manifest.in", mode: 0o644, content: "of program"},
		entry{name: "demo-1/program/bin/demo", mode: 0o755, content: treeCommand},
		entry{name: "demo-1/program/share/doc/demo", mode: 0o644},
		entry{name: "demo-1/data-mac/manifest.in", mode: 0o644, content: "of data"},
		entry{name: "demo-1/data-mac/share/greeting", mode: 0o644, content: "hello"},
		entry{name: "demo-1/data-mac/share/doc/data", mode: 0o644},
		entry{name: "demo-1/data-mac/data", link: "share"},
		entry{name: "demo-1/extra/share/extra", mode: 0o644},
	)))
	m.mustPunch("install", "demo")
	m.expectPrints("demo", "hello")
	dir := filepath.Join(m.app.Home, "packages", "demo", "1.0.0")
	for _, name := range []string{"share/doc/demo", "share/doc/data", "data/greeting"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("a merged file is missing: %v", err)
		}
	}
	for _, name := range []string{"README", "manifest.in", "program", "data-mac", "extra", "share/extra"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s was kept", name)
		}
	}
}

func TestDirectoriesThatCannotBeMergedAreRejected(t *testing.T) {
	demo := entry{name: "demo-1/program/bin/demo", mode: 0o755, content: script("demo 1.0.0")}
	data := entry{name: "demo-1/data-mac/share/greeting", mode: 0o644}
	tests := map[string]struct {
		entries []entry
		wantErr string
	}{
		"missing":       {[]entry{demo, {name: "demo-1/README", mode: 0o644}}, "data-*"},
		"ambiguous":     {[]entry{demo, data, {name: "demo-1/data-linux/share/greeting", mode: 0o644}}, "data-*"},
		"a link":        {[]entry{demo, {name: "demo-1/data-mac", link: "program"}}, "data-*"},
		"the same file": {[]entry{demo, data, {name: "demo-1/data-mac/bin/demo", mode: 0o755}}, "bin/demo"},
		"a file and a directory": {[]entry{demo, data,
			{name: "demo-1/data-mac/bin/demo/file", mode: 0o644}}, "bin/demo"},
		"a link and a directory": {[]entry{demo, data,
			{name: "demo-1/program/share/doc", link: "../bin"}, {name: "demo-1/data-mac/share/doc/data", mode: 0o644}}, "share/doc"},
		"a link that leaves the Package": {[]entry{demo, data,
			{name: "demo-1/data-mac/share/up", link: "../../README"}, {name: "demo-1/README", mode: 0o644}}, "symlink"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.addRecipe("demo", mergingRecipe+archiveRecipe(".tar.gz", `demo = "bin/demo"`))
			m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t, tt.entries...)))
			m.expectFailure([]string{"install", "demo"}, "demo-1.0.0.tar.gz", tt.wantErr)
			m.expectNothingActive()
		})
	}
}

func TestChangingWhatIsMergedInstallsAgain(t *testing.T) {
	m := newMachine(t)
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t,
		entry{name: "demo-1/program/bin/demo", mode: 0o755, content: treeCommand},
		entry{name: "demo-1/data-mac/share/greeting", mode: 0o644, content: "hello"},
	)))
	m.addRecipe("demo", "merge = [\"program\"]\n"+archiveRecipe(".tar.gz", `demo = "bin/demo"`))
	m.mustPunch("install", "demo")
	m.addRecipe("demo", mergingRecipe+archiveRecipe(".tar.gz", `demo = "bin/demo"`))
	m.mustPunch("install", "demo")
	m.expectPrints("demo", "hello")
}
