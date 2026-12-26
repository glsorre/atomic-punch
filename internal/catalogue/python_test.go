package catalogue_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/sitetest"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

const pythonRecipe = `
site = "github.com/astral-sh/python-build-standalone"

[files]
linux-x86_64 = "cpython-{version}+*-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz"
`

func pythonBuild(version, content string) sitetest.Release {
	return sitetest.Release{Version: version, Files: []sitetest.File{
		{Name: "cpython-" + version + "-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz", Content: content},
	}}
}

// publishPython runs the job with a Recipe for Python only.
func publishPython(j job, site *sitetest.Server) []upstream.Release {
	j.Helper()
	if err := os.RemoveAll(filepath.Join(j.recipes, "demo.toml")); err != nil {
		j.Fatal(err)
	}
	j.addRecipe("python", pythonRecipe)
	if err := catalogue.Publish(j.Context(), upstream.Client{PythonURL: site.URL}, j.recipes, j.dir); err != nil {
		j.Fatal(err)
	}
	return j.published().Packages["python"].Releases
}

func TestPythonHistoryIsTheNewest20AndTheNewestOfEachOlderMinorLine(t *testing.T) {
	builds := []sitetest.Release{
		pythonBuild("3.12.9+20250317", "x"), pythonBuild("3.12.10+20250529", "x"),
		pythonBuild("3.9.24+20251028", "x"), pythonBuild("3.9.25+20251031", "x"), pythonBuild("2.7.18+20200418", "x"),
	}
	want := []string{}
	for i := range 25 { // 3.14.0 to 3.14.24
		builds = append(builds, pythonBuild(fmt.Sprintf("3.14.%d+20261215", i), "x"))
	}
	for i := 24; i >= 5; i-- {
		want = append(want, fmt.Sprintf("3.14.%d", i))
	}
	want = append(want, "3.12.10", "3.9.25", "2.7.18")
	site := sitetest.StartPython(t, builds...)
	got := []string{}
	for _, r := range publishPython(newJob(t), site) {
		got = append(got, r.Version)
	}
	if !slices.Equal(got, want) {
		t.Errorf("got versions %v, want %v", got, want)
	}
	if n := site.Downloads(); n != 0 {
		t.Errorf("downloaded %d files instead of using the published checksums", n)
	}
}

// Unlike a file that was swapped, another build has another name.
func TestAnotherBuildOfAPythonVersionReplacesTheOneBefore(t *testing.T) {
	j := newJob(t)
	site := sitetest.StartPython(t, pythonBuild("3.14.11+20261211", "hello"))
	publishPython(j, site)
	site.SetReleases(pythonBuild("3.14.11+20261215", "world"), pythonBuild("3.14.11+20261211", "hello"))
	got := publishPython(j, site)
	if len(got) != 1 || got[0].Files[recipe.LinuxX8664].SHA256 != worldSHA256 {
		t.Errorf("got releases %+v, want 3.14.11 once, with the newest build", got)
	}
}
