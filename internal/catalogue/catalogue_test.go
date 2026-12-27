package catalogue_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/githubtest"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

const demoRecipe = `
[github]
repo = "acme/demo"
tag = "v{version}"

[files]
macos-arm64 = "demo-mac"
linux-x86_64 = "demo-linux"
`

// job runs the publishing job against a fake GitHub.
type job struct {
	*testing.T
	github  *githubtest.Server
	recipes string // the directory of Recipes
	dir     string // the directory of published files
	file    string // the published file for clients
}

func newJob(t *testing.T, releases ...githubtest.Release) job {
	t.Helper()
	dir := t.TempDir()
	j := job{
		T:       t,
		github:  githubtest.StartServer(t, releases...),
		recipes: filepath.Join(dir, "recipes"),
		dir:     dir,
		file:    filepath.Join(dir, "catalogue.json"),
	}
	if err := os.Mkdir(j.recipes, 0o755); err != nil {
		t.Fatal(err)
	}
	j.addRecipe("demo", demoRecipe)
	return j
}

func (j job) addRecipe(name, text string) {
	j.Helper()
	if err := os.WriteFile(filepath.Join(j.recipes, name+".toml"), []byte(text), 0o644); err != nil {
		j.Fatal(err)
	}
}

func (j job) run() error {
	return catalogue.Publish(j.Context(), upstream.Client{GitHubURL: j.github.URL}, j.recipes, j.dir)
}

func (j job) mustRun() {
	j.Helper()
	if err := j.run(); err != nil {
		j.Fatal(err)
	}
}

func (j job) text() string {
	j.Helper()
	text, err := os.ReadFile(j.file)
	if err != nil {
		j.Fatal(err)
	}
	return string(text)
}

func (j job) published() catalogue.Shared {
	j.Helper()
	shared, err := catalogue.Parse([]byte(j.text()))
	if err != nil {
		j.Fatal(err)
	}
	return shared
}

func release(tag, content string) githubtest.Release {
	return githubtest.Release{Tag: tag, Files: []githubtest.File{{Name: "demo-mac", Content: content}}}
}

func undigested(tag, content string) githubtest.Release {
	r := release(tag, content)
	r.Files[0].NoDigest = true
	return r
}

// SHA-256 checksums of the contents used in these tests.
const (
	helloSHA256 = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	worldSHA256 = "486ea46224d1bb4fb680f34f7c9ad96a8f24ec88be73ea8e5a6c65260e9cb8a7"
)

func TestPublishedFileHoldsRecipesAndReleases(t *testing.T) {
	j := newJob(t, release("v1.0.0", "hello"))
	j.mustRun()
	demo := j.published().Packages["demo"]
	r, err := recipe.Parse("demo", demo.Recipe, "")
	if err != nil || r.GitHub.Repo != "acme/demo" {
		t.Errorf("got Recipe %+v, error %v", r, err)
	}
	if len(demo.Releases) != 1 || demo.Releases[0].Version != "1.0.0" {
		t.Fatalf("got releases %+v, want 1.0.0", demo.Releases)
	}
	want := upstream.File{Name: "demo-mac", URL: j.github.URL + "/download/acme/demo/v1.0.0/demo-mac", SHA256: helloSHA256}
	if got := demo.Releases[0].Files[recipe.MacOSARM64]; got != want {
		t.Errorf("got file %+v, want %+v", got, want)
	}
}

func (j job) versions() []string {
	j.Helper()
	versions := []string{}
	for _, r := range j.published().Packages["demo"].Releases {
		versions = append(versions, r.Version)
	}
	return versions
}

func (j job) macSHA256() string {
	j.Helper()
	releases := j.published().Packages["demo"].Releases
	if len(releases) == 0 {
		j.Fatal("no releases")
	}
	return releases[0].Files[recipe.MacOSARM64].SHA256
}

func TestHistoryIsTheNewest20AndTheNewestOfEachOlderMajorLine(t *testing.T) {
	releases := []githubtest.Release{
		release("v1.0.0", "x"), release("v1.5.0", "x"), release("v2.9.0", "x"), release("v2.10.0", "x"),
	}
	want := []string{}
	for i := range 25 { // 3.0.0 to 3.24.0
		releases = append(releases, release(fmt.Sprintf("v3.%d.0", i), "x"))
	}
	for i := 24; i >= 5; i-- {
		want = append(want, fmt.Sprintf("3.%d.0", i))
	}
	want = append(want, "2.10.0", "1.5.0")
	j := newJob(t, releases...)
	j.mustRun()
	if got := j.versions(); !slices.Equal(got, want) {
		t.Errorf("got versions %v, want %v", got, want)
	}
}

func TestMissingChecksumIsComputedOnceAndReused(t *testing.T) {
	j := newJob(t, undigested("v1.0.0", "hello"))
	j.mustRun()
	if got := j.macSHA256(); got != helloSHA256 {
		t.Errorf("got checksum %q, want %q", got, helloSHA256)
	}
	first := j.text()
	j.mustRun()
	if got := j.github.Downloads(); got != 1 {
		t.Errorf("downloaded %d times, want once", got)
	}
	if j.text() != first {
		t.Error("the file changed although no Upstream did")
	}
}

func TestPublishedChecksumsAreNotComputed(t *testing.T) {
	j := newJob(t, release("v1.0.0", "hello"))
	j.mustRun()
	if got := j.github.Downloads(); got != 0 {
		t.Errorf("downloaded %d files, want none", got)
	}
}

func expectError(t *testing.T, err error, mentions ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("got no error")
	}
	for _, want := range mentions {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestChangedChecksumFailsAndIsNotPublished(t *testing.T) {
	tests := map[string]struct{ before, after githubtest.Release }{
		"published by the Upstream": {release("v1.0.0", "hello"), release("v1.0.0", "world")},
		"computed before":           {undigested("v1.0.0", "hello"), release("v1.0.0", "world")},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			j := newJob(t, tt.before)
			j.mustRun()
			j.github.SetReleases(tt.after)
			for range 2 { // it keeps failing until someone looks into it
				expectError(t, j.run(), "demo", "1.0.0", helloSHA256, worldSHA256)
				if got := j.macSHA256(); got != helloSHA256 {
					t.Errorf("got checksum %q, want the recorded one", got)
				}
			}
		})
	}
}

func TestChangedChecksumFailsAfterTheVersionWasAway(t *testing.T) {
	j := newJob(t, release("v1.1.0", "x"), release("v1.0.0", "hello"))
	j.mustRun()
	j.github.SetReleases(release("v1.1.0", "x"))
	j.mustRun()
	j.github.SetReleases(release("v1.1.0", "x"), release("v1.0.0", "world"))
	expectError(t, j.run(), "1.0.0", helloSHA256, worldSHA256)
}

func TestComputedChecksumIsReusedAfterItsPackageFailed(t *testing.T) {
	j := newJob(t, release("v1.0.0", "hello"))
	j.mustRun()
	j.github.SetReleases(undigested("v1.1.0", "x"), release("v1.0.0", "world"))
	for range 2 {
		expectError(t, j.run(), "1.0.0")
	}
	if got := j.github.Downloads(); got != 1 {
		t.Errorf("downloaded %d times, want once", got)
	}
}

const goneRecipe = `
[github]
repo = "acme/gone"
tag = "v{version}"

[files]
macos-arm64 = "gone"
`

func TestFailedPackageKeepsItsLastStateWhileOthersAreUpdated(t *testing.T) {
	failures := map[string]string{
		"Upstream fails":     goneRecipe,
		"no usable releases": strings.ReplaceAll(demoRecipe, "demo-", "misspelt-"),
		"invalid Recipe":     "nonsense",
	}
	for name, broken := range failures {
		t.Run(name, func(t *testing.T) {
			j := newJob(t, release("v1.0.0", "hello"))
			j.addRecipe("another", demoRecipe) // comes before demo
			j.mustRun()
			before := j.published().Packages["another"]

			j.addRecipe("another", broken)
			j.github.SetReleases(release("v1.1.0", "world"), release("v1.0.0", "hello"))
			expectError(t, j.run(), "another")
			if got := j.versions(); !slices.Equal(got, []string{"1.1.0", "1.0.0"}) {
				t.Errorf("got versions %v of the working Package", got)
			}
			if got := j.published().Packages["another"]; !reflect.DeepEqual(got, before) {
				t.Errorf("got %+v for the failed Package, want %+v", got, before)
			}
		})
	}
}

func TestNewPackageThatFailsIsLeftOut(t *testing.T) {
	j := newJob(t, release("v1.0.0", "hello"))
	j.addRecipe("gone", goneRecipe)
	expectError(t, j.run(), "gone")
	if _, ok := j.published().Packages["gone"]; ok {
		t.Error("a Package without known versions was published")
	}
	if got := j.versions(); len(got) != 1 {
		t.Errorf("got versions %v of the working Package", got)
	}
}

func TestPackageWithoutARecipeIsDropped(t *testing.T) {
	j := newJob(t, release("v1.0.0", "hello"))
	j.addRecipe("another", demoRecipe)
	j.mustRun()
	if err := os.Remove(filepath.Join(j.recipes, "another.toml")); err != nil {
		t.Fatal(err)
	}
	j.mustRun()
	if got := j.published().Packages; len(got) != 1 {
		t.Errorf("got %d Packages, want only demo", len(got))
	}
}

func TestUnusableInputLeavesTheFileAlone(t *testing.T) {
	const newer = `{"format": 2, "packages": []}`
	t.Run("newer format", func(t *testing.T) {
		j := newJob(t, release("v1.0.0", "hello"))
		if err := os.WriteFile(j.file, []byte(newer), 0o644); err != nil {
			t.Fatal(err)
		}
		expectError(t, j.run(), "format 2")
		if j.text() != newer {
			t.Error("the file was overwritten")
		}
	})
	t.Run("no Recipes", func(t *testing.T) {
		j := newJob(t, release("v1.0.0", "hello"))
		j.mustRun()
		before := j.text()
		j.recipes = t.TempDir()
		expectError(t, j.run(), "no Recipes")
		if j.text() != before {
			t.Error("the file was overwritten")
		}
	})
}

func TestExtraFilesArePublishedWithChecksums(t *testing.T) {
	withExtra := func(content string) githubtest.Release {
		r := release("v1.0.0", "hello")
		r.Files = append(r.Files, githubtest.File{Name: "pages-1.0.0", Content: content, NoDigest: true})
		return r
	}
	j := newJob(t, withExtra("world"))
	j.addRecipe("demo", demoRecipe+"[extra-files]\n\"man/demo.1\" = \"pages-{version}\"\n")
	j.mustRun()
	want := upstream.File{Name: "pages-1.0.0", URL: j.github.URL + "/download/acme/demo/v1.0.0/pages-1.0.0", SHA256: worldSHA256}
	if got := j.published().Packages["demo"].Releases[0].Extra["man/demo.1"]; got != want {
		t.Errorf("got file %+v, want %+v", got, want)
	}

	swapped := withExtra("swapped")
	swapped.Files[1].NoDigest = false
	j.github.SetReleases(swapped)
	expectError(t, j.run(), "demo/1.0.0/pages-1.0.0", "changed")
	if got := j.published().Packages["demo"].Releases[0].Extra["man/demo.1"]; got != want {
		t.Errorf("after the file was swapped, got %+v, want %+v", got, want)
	}
}

func TestRecipeForANewerPunchIsPublishedWithItsMinimum(t *testing.T) {
	const text = "minimum-punch = \"99.0.0\"\n" + demoRecipe
	j := newJob(t, release("v1.0.0", "hello"))
	j.addRecipe("demo", text)
	j.mustRun()
	if got := j.published().Packages["demo"].Recipe; got != text {
		t.Errorf("published the Recipe %q, want %q", got, text)
	}
}

func (j job) describe(text string) {
	j.Helper()
	if err := os.WriteFile(filepath.Join(j.recipes, "descriptions.json"), []byte(text), 0o644); err != nil {
		j.Fatal(err)
	}
}

func (j job) expectDescription(name, want string) {
	j.Helper()
	p, ok := j.published().Packages[name]
	if !ok || p.Description != want {
		j.Errorf("%s is published: %v, with description %q, want %q", name, ok, p.Description, want)
	}
}

func TestDescriptionsArePublished(t *testing.T) {
	j := newJob(t, release("v1.0.0", "hello"))
	j.addRecipe("plain", demoRecipe)
	j.describe(`{"demo": "Shows things", "nosuch": "Has no Recipe"}`)
	j.mustRun()
	j.expectDescription("demo", "Shows things")
	j.expectDescription("plain", "")
	if n := len(j.published().Packages); n != 2 {
		t.Errorf("published %d Packages, want 2", n)
	}
}

func TestDescriptionIsUpdatedEvenIfTheUpstreamFails(t *testing.T) {
	j := newJob(t, release("v1.0.0", "hello"))
	j.describe(`{"demo": "Shows things"}`)
	j.mustRun()
	j.github.SetReleases()
	j.describe(`{"demo": "Shows more"}`)
	if j.run() == nil {
		t.Error("the job succeeded with no releases")
	}
	j.expectDescription("demo", "Shows more")
}

func TestUnreadableDescriptionsKeepTheLastOnes(t *testing.T) {
	j := newJob(t, release("v1.0.0", "hello"))
	j.describe(`{"demo": "Shows things"}`)
	j.mustRun()
	j.github.SetReleases(release("v2.0.0", "world"), release("v1.0.0", "hello"))
	j.describe(`{"demo": `)
	if err := j.run(); err == nil || !strings.Contains(err.Error(), "descriptions.json") {
		t.Errorf("got error %v, want one about descriptions.json", err)
	}
	j.expectDescription("demo", "Shows things")
	if got := j.versions(); !slices.Equal(got, []string{"2.0.0", "1.0.0"}) {
		t.Errorf("published %v", got)
	}
}
