package cli_test

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageWhoseReleasesArePrereleases(t *testing.T) {
	m := newSharedMachine(t, demoRelease("0.9.0"))
	writeFile(t, filepath.Join(m.recipes, "demo.toml"),
		strings.Replace(demoRecipe, "[github]\n", "[github]\nprerelease-versions = true\n", 1))
	m.release(demoRelease("1.0.0-rc.9"))
	m.mustPunch("install", "demo")
	m.expectListed("demo", "1.0.0-rc.9")

	m.release(demoRelease("1.0.0-rc.10"))
	m.mustPunch("upgrade", "--refresh")
	m.expectListed("demo", "1.0.0-rc.10")
	m.mustPunch("rollback", "demo")
	m.expectListed("demo", "1.0.0-rc.9")

	// The final release is newer than any that led to it.
	m.release(demoRelease("1.0.0-rc.10"), demoRelease("1.0.0"))
	m.mustPunch("upgrade", "--refresh")
	m.expectListed("demo", "1.0.0")

	m.mustPunch("install", "demo@1.0.0-rc.10")
	m.mustPunch("upgrade", "--refresh")
	m.expectListed("demo", "1.0.0-rc.10")
}
