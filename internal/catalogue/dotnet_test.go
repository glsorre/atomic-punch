package catalogue_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/sitetest"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

const dotnetRecipe = `
site = "dotnet.microsoft.com"

[files]
linux-x86_64 = "dotnet-sdk-linux-x64.tar.gz"
`

func sdk(version, content string) sitetest.Release {
	return sitetest.Release{Version: version, Files: []sitetest.File{{Name: "dotnet-sdk-linux-x64.tar.gz", Content: content}}}
}

// dotnetJob is a job with a Recipe for .NET only.
type dotnetJob struct {
	job
	site *sitetest.Server
}

func newDotnetJob(t *testing.T, releases ...sitetest.Release) dotnetJob {
	t.Helper()
	j := dotnetJob{newJob(t), sitetest.StartDotnet(t, releases...)}
	if err := os.Remove(filepath.Join(j.recipes, "demo.toml")); err != nil {
		t.Fatal(err)
	}
	j.addRecipe("dotnet", dotnetRecipe)
	return j
}

func (j dotnetJob) run() error {
	return catalogue.Publish(j.Context(), upstream.Client{DotnetURL: j.site.URL}, j.recipes, j.dir)
}

// sha256s returns the checksum of each published version.
func (j dotnetJob) sha256s() (versions, sums []string) {
	j.Helper()
	for _, r := range j.published().Packages["dotnet"].Releases {
		versions = append(versions, r.Version)
		sums = append(sums, r.Files[recipe.LinuxX8664].SHA256)
	}
	return versions, sums
}

func (j dotnetJob) expectPublished(wantVersions, wantSums []string) {
	j.Helper()
	if versions, sums := j.sha256s(); !slices.Equal(versions, wantVersions) || !slices.Equal(sums, wantSums) {
		j.Errorf("published %v with checksums %v, want %v with %v", versions, sums, wantVersions, wantSums)
	}
}

func TestDotnetHistoryIsTheNewestSDKOfEachSupportedLine(t *testing.T) {
	old := sdk("9.0.321", "x")
	old.EndOfLife = true
	j := newDotnetJob(t, sdk("10.0.405", "hello"), sdk("10.0.116", "x"), sdk("11.0.101", "world"), sdk("11.0.100", "x"), old)
	for range 2 {
		if err := j.run(); err != nil {
			t.Fatal(err)
		}
		j.expectPublished([]string{"11.0.101", "10.0.405"}, []string{worldSHA256, helloSHA256})
		if n := j.site.Downloads(); n != 2 {
			t.Errorf("downloaded %d files so far, want each published one once", n)
		}
	}
}

func TestDotnetFileMustMatchItsSHA512(t *testing.T) {
	bad := sdk("10.0.405", "world")
	bad.Files[0].SHA512 = "abcd"
	j := newDotnetJob(t, sdk("10.0.404", "hello"))
	if err := j.run(); err != nil {
		t.Fatal(err)
	}
	j.site.SetReleases(bad)
	for range 2 { // the first failure must record nothing
		expectError(t, j.run(), "dotnet", "10.0.405", "SHA-512", "abcd")
		j.expectPublished([]string{"10.0.404"}, []string{helloSHA256})
	}
}

func TestChangedSHA512Fails(t *testing.T) {
	j := newDotnetJob(t, sdk("10.0.405", "hello"))
	if err := j.run(); err != nil {
		t.Fatal(err)
	}
	j.site.SetReleases(sdk("10.0.405", "world"))
	for range 2 {
		expectError(t, j.run(), "dotnet/10.0.405", "changed")
		j.expectPublished([]string{"10.0.405"}, []string{helloSHA256})
	}
}
