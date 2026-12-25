// Package upstream asks a Package's Upstream which releases it has published.
// It is separate from the client so that the job publishing the Shared Catalogue
// can use it too (see ADR 0002).
package upstream

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/glsorre/atomic-punch/internal/recipe"
)

// GitHubURL is the base URL of GitHub's public API.
const GitHubURL = "https://api.github.com"

// Client asks Upstreams for their releases.
type Client struct {
	GitHubURL   string
	GitHubToken string // raises GitHub's rate limit; may be empty
}

// Release is one version of a Package, with the file for each platform the
// Upstream built it for.
type Release struct {
	Version string                   `json:"version"`
	Files   map[recipe.Platform]File `json:"files"`
}

// File is a downloadable file. SHA256 is lowercase hex, or empty if the
// Upstream publishes no checksum for it.
type File struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

// Releases returns every installable release, newest version first.
// Prereleases, moving tags and releases with none of the Recipe's files are
// left out.
func (c Client) Releases(ctx context.Context, r recipe.Recipe) ([]Release, error) {
	var releases []Release
	for page, more := 1, true; more; page++ {
		var listed []githubRelease
		var err error
		listed, more, err = c.githubPage(ctx, r.GitHub.Repo, page)
		if err != nil {
			return nil, fmt.Errorf("asking GitHub for the releases of %s: %w", r.GitHub.Repo, err)
		}
		for _, l := range listed {
			if release, ok := l.release(r); ok {
				releases = append(releases, release)
			}
		}
	}
	slices.SortStableFunc(releases, func(a, b Release) int {
		return CompareVersions(b.Version, a.Version)
	})
	return releases, nil
}

// Release returns the given version, or ok false if Releases would not have it.
// It takes a single request.
func (c Client) Release(ctx context.Context, r recipe.Recipe, version string) (release Release, ok bool, err error) {
	tag := strings.ReplaceAll(r.GitHub.Tag, recipe.VersionPlaceholder, version)
	var found githubRelease
	_, err = c.get(ctx, fmt.Sprintf("/repos/%s/releases/tags/%s", r.GitHub.Repo, url.PathEscape(tag)), &found)
	if errors.Is(err, errNotFound) {
		return Release{}, false, nil
	}
	if err != nil {
		return Release{}, false, fmt.Errorf("asking GitHub for release %s of %s: %w", tag, r.GitHub.Repo, err)
	}
	release, ok = found.release(r)
	return release, ok, nil
}

// Download starts downloading file, whose checksum the caller must verify.
func Download(ctx context.Context, file File) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, file.URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Join(fmt.Errorf("downloading %s: %s", file.URL, resp.Status), resp.Body.Close())
	}
	return resp.Body, nil
}

type githubRelease struct {
	Tag        string `json:"tag_name"`
	Prerelease bool   `json:"prerelease"`
	Draft      bool   `json:"draft"`
	Assets     []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"` // "sha256:<hex>", or null for older files
	} `json:"assets"`
}

func (c Client) githubPage(ctx context.Context, repo string, page int) (releases []githubRelease, more bool, err error) {
	header, err := c.get(ctx, fmt.Sprintf("/repos/%s/releases?per_page=100&page=%d", repo, page), &releases)
	if err != nil {
		return nil, false, err
	}
	return releases, strings.Contains(header.Get("Link"), `rel="next"`), nil
}

var errNotFound = errors.New("unexpected response 404 Not Found")

// get asks GitHub's API for path and decodes the response into result.
func (c Client) get(ctx context.Context, path string, result any) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.GitHubURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.GitHubToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.GitHubToken)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if resp.StatusCode != http.StatusOK {
		if resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return nil, fmt.Errorf("rate limit reached, try again within the hour")
		}
		return nil, fmt.Errorf("unexpected response %s", resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return nil, err
	}
	return resp.Header, nil
}

// release returns l as a release of r's Package, or ok false if it is not an
// installable one.
func (l githubRelease) release(r recipe.Recipe) (release Release, ok bool) {
	version, ok := versionFromTag(r.GitHub.Tag, l.Tag)
	if !ok || l.Prerelease || l.Draft {
		return Release{}, false
	}
	files := l.filesFor(r, version)
	return Release{Version: version, Files: files}, len(files) > 0
}

func (l githubRelease) filesFor(r recipe.Recipe, version string) map[recipe.Platform]File {
	files := map[recipe.Platform]File{}
	for platform, name := range r.Files {
		name = strings.ReplaceAll(name, recipe.VersionPlaceholder, version)
		for _, asset := range l.Assets {
			if asset.Name == name {
				sha256, _ := strings.CutPrefix(asset.Digest, "sha256:")
				files[platform] = File{Name: name, URL: asset.URL, SHA256: sha256}
			}
		}
	}
	return files
}

// versionPattern accepts only dotted numbers, which rules out moving tags such
// as "stable" and prereleases such as "2.0.0-rc.1". It also makes a version
// safe to use as a directory name.
var versionPattern = regexp.MustCompile(`^\d{1,18}(\.\d{1,18})*$`)

func versionFromTag(pattern, tag string) (version string, ok bool) {
	prefix, suffix, _ := strings.Cut(pattern, recipe.VersionPlaceholder)
	version, hasPrefix := strings.CutPrefix(tag, prefix)
	version, hasSuffix := strings.CutSuffix(version, suffix)
	return version, hasPrefix && hasSuffix && versionPattern.MatchString(version)
}

// CompareVersions orders the versions of Releases: it is negative if a is older
// than b, and positive if it is newer.
func CompareVersions(a, b string) int {
	return slices.CompareFunc(strings.Split(a, "."), strings.Split(b, "."), func(x, y string) int {
		m, _ := strconv.Atoi(x)
		n, _ := strconv.Atoi(y)
		return cmp.Compare(m, n)
	})
}
