package upstream_test

import (
	"cmp"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/githubtest"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

var demo = recipe.Recipe{
	Name:   "demo",
	GitHub: recipe.GitHub{Repo: "acme/demo", Tag: "v{version}"},
	Files: map[recipe.Platform]string{
		recipe.MacOSARM64: "demo-mac",
		recipe.LinuxX8664: "demo-linux",
	},
}

func release(tag string) githubtest.Release {
	return githubtest.Release{Tag: tag, Files: []githubtest.File{{Name: "demo-mac", Content: "x"}}}
}

func releasesOf(t *testing.T, releases ...githubtest.Release) []upstream.Release {
	t.Helper()
	client := upstream.Client{GitHubURL: githubtest.Start(t, releases...)}
	got, err := client.Releases(t.Context(), demo)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func versionsOf(t *testing.T, releases ...githubtest.Release) []string {
	t.Helper()
	versions := []string{}
	for _, r := range releasesOf(t, releases...) {
		versions = append(versions, r.Version)
	}
	return versions
}

func expectVersions(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got versions %v, want %v", got, want)
	}
}

func TestReleaseHasFilePerPlatformWithChecksum(t *testing.T) {
	got := releasesOf(t, githubtest.Release{Tag: "v1.0.0", Files: []githubtest.File{
		{Name: "demo-mac", Content: "hello"},
		{Name: "demo-linux", Content: "old", NoDigest: true},
		{Name: "demo-windows.exe", Content: "ignored"},
	}})
	if len(got) != 1 || len(got[0].Files) != 2 {
		t.Fatalf("got %+v, want one release with two files", got)
	}
	mac := got[0].Files[recipe.MacOSARM64]
	if want := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"; mac.SHA256 != want {
		t.Errorf("got checksum %q, want %q", mac.SHA256, want)
	}
	if !strings.HasSuffix(mac.URL, "/v1.0.0/demo-mac") {
		t.Errorf("got URL %q", mac.URL)
	}
	if linux := got[0].Files[recipe.LinuxX8664]; linux.SHA256 != "" {
		t.Errorf("got checksum %q for a file GitHub has no digest for", linux.SHA256)
	}
}

func TestFileNameCanContainTheVersion(t *testing.T) {
	r := demo
	r.Files = map[recipe.Platform]string{recipe.MacOSARM64: "demo_{version}_mac.zip"}
	client := upstream.Client{GitHubURL: githubtest.Start(t, githubtest.Release{Tag: "v1.2.0", Files: []githubtest.File{
		{Name: "demo_1.1.0_mac.zip"},
		{Name: "demo_1.2.0_mac.zip"},
	}})}
	got, err := client.Releases(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Files[recipe.MacOSARM64].Name != "demo_1.2.0_mac.zip" {
		t.Errorf("got %+v, want the file for 1.2.0", got)
	}
}

func TestReleasesAreNewestVersionFirst(t *testing.T) {
	// A fix to an old line can be published after a newer version.
	got := versionsOf(t, release("v1.9.1"), release("v1.10.0"), release("v1.9"), release("v2.0.0"))
	expectVersions(t, got, "2.0.0", "1.10.0", "1.9.1", "1.9")
}

func TestPrereleasesAreLeftOut(t *testing.T) {
	flagged := release("v3.0.0")
	flagged.Prerelease = true
	// Upstreams sometimes forget to flag a prerelease.
	got := versionsOf(t, flagged, release("v2.0.0-rc.1"), release("v2.0.0rc1"), release("v1.0.0"))
	expectVersions(t, got, "1.0.0")
}

func TestPrereleaseVersionsCountIfTheRecipeSaysSo(t *testing.T) {
	flagged := release("v1.0.0-rc.103")
	flagged.Prerelease = true
	r := demo
	r.GitHub.PrereleaseVersions = true
	client := upstream.Client{GitHubURL: githubtest.Start(t, release("v1.0.0-rc.99"), flagged, release("v0.9.0"),
		release("v1.0.0-rc.107"), release("v1.0.0"), release("nightly"), release("v1.0.0-rc..1"), release("v1.0.0-rc/1"),
		release("pack-v1.0.0-rc.108"))}
	releases, err := client.Releases(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range releases {
		got = append(got, r.Version)
	}
	expectVersions(t, got, "1.0.0", "1.0.0-rc.107", "1.0.0-rc.99", "0.9.0")

	for version, want := range map[string]bool{"1.0.0-rc.107": true, "1.0.0-rc.103": false} {
		if _, ok, err := client.Release(t.Context(), r, version); err != nil || ok != want {
			t.Errorf("%s: got ok %v (err %v), want %v", version, ok, err, want)
		}
	}
	if _, ok, err := client.Release(t.Context(), demo, "1.0.0-rc.107"); err != nil || ok {
		t.Errorf("got ok %v (err %v) for a Recipe that does not say so", ok, err)
	}
}

func TestVersionsAreInTheOrderOfSemanticVersioning(t *testing.T) {
	ordered := []string{"0.9", "1.0.0-1", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta.2",
		"1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.0.1-rc.1", "1.0.1", "1.10.0"}
	for i, a := range ordered {
		for j, b := range ordered {
			if got, want := upstream.CompareVersions(a, b), cmp.Compare(i, j); got != want {
				t.Errorf("comparing %s with %s: got %d, want %d", a, b, got, want)
			}
		}
	}
}

func TestLinesOfPrereleases(t *testing.T) {
	for version, want := range map[string][2]string{"2-rc.1": {"2", "2."}, "2.1-rc.1": {"2", "2.1"}, "2.1.0-rc.1": {"2", "2.1"}} {
		if got := [2]string{upstream.Major(version), upstream.Minor(version)}; got != want {
			t.Errorf("%s: got lines %q, want %q", version, got, want)
		}
	}
}

func TestMovingTagsAreLeftOut(t *testing.T) {
	got := versionsOf(t, release("stable"), release("nightly"), release("vstable"), release("v1.0.0"))
	expectVersions(t, got, "1.0.0")
}

func TestReleasesWithNoUsableFilesAreLeftOut(t *testing.T) {
	got := versionsOf(t,
		githubtest.Release{Tag: "v3.0.0"},
		githubtest.Release{Tag: "v2.0.0", Files: []githubtest.File{{Name: "source.tar.gz"}}},
		release("v1.0.0"),
	)
	expectVersions(t, got, "1.0.0")
}

func TestReleasesBeyondTheFirstPageAreFound(t *testing.T) {
	var releases []githubtest.Release
	for i := range 250 {
		releases = append(releases, release(fmt.Sprintf("v1.%d.0", i)))
	}
	got := versionsOf(t, releases...)
	if len(got) != 250 || got[0] != "1.249.0" {
		t.Errorf("got %d versions, want 250 starting with 1.249.0", len(got))
	}
}

func TestUpstreamFailuresAreExplained(t *testing.T) {
	tests := map[string]struct {
		status    int
		remaining string
		want      string
	}{
		"repository gone": {http.StatusNotFound, "59", "acme/demo"},
		"rate limited":    {http.StatusForbidden, "0", "rate limit"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-RateLimit-Remaining", tt.remaining)
				w.WriteHeader(tt.status)
				fmt.Fprint(w, `{"message":"no"}`)
			}))
			defer server.Close()
			_, err := upstream.Client{GitHubURL: server.URL}.Releases(t.Context(), demo)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got error %v, want one mentioning %q", err, tt.want)
			}
		})
	}
}

func TestTokenIsSentToTheAPIOnly(t *testing.T) {
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		got = append(got, req.Header.Get("Authorization"))
		fmt.Fprint(w, "[]")
	}))
	defer server.Close()
	client := upstream.Client{GitHubURL: server.URL, GitHubToken: "t0ken"}
	if _, err := client.Releases(t.Context(), demo); err != nil {
		t.Fatal(err)
	}
	body, err := upstream.Download(t.Context(), upstream.File{URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	body.Close()
	if want := []string{"Bearer t0ken", ""}; !slices.Equal(got, want) {
		t.Errorf("got Authorization headers %q, want %q", got, want)
	}
}

func TestSingleReleaseIsFoundByVersion(t *testing.T) {
	prerelease := release("v3.0.0")
	prerelease.Prerelease = true
	server := githubtest.StartServer(t, prerelease, release("v2.0.0"), githubtest.Release{Tag: "v1.0.0"})
	client := upstream.Client{GitHubURL: server.URL}
	for version, want := range map[string]bool{
		"2.0.0": true,
		"3.0.0": false, // a prerelease
		"1.0.0": false, // has no usable files
		"9.0.0": false,
	} {
		got, ok, err := client.Release(t.Context(), demo, version)
		if err != nil || ok != want {
			t.Errorf("Release(%s) returned ok %t and error %v, want ok %t", version, ok, err, want)
		}
		if ok && got.Version != version {
			t.Errorf("Release(%s) returned version %s", version, got.Version)
		}
	}
}
