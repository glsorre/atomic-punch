// Package upstream asks a Package's Upstream which releases it has published.
// It is separate from the client so that the job publishing the Shared Catalogue
// can use it too (see ADR 0002).
package upstream

import (
	"cmp"
	"context"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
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
	NodeURL     string
	GoURL       string
	AdoptiumURL string
	DotnetURL   string
	ZigURL      string
	RustURL     string
	PythonURL   string
}

// Release is one version of a Package, with the file for each platform the
// Upstream built it for.
type Release struct {
	Version string `json:"version"`
	// LTS is whether the Upstream supports the version for longer than others.
	LTS bool `json:"lts,omitempty"`
	// EndOfLife is whether the Upstream no longer supports the version's line. It
	// is only known for DotnetSite.
	EndOfLife bool                     `json:"-"`
	Files     map[recipe.Platform]File `json:"files"`
	// Extra has the files of recipe.Recipe.ExtraFiles that the release has, by
	// their path within the Package.
	Extra map[string]File `json:"extra,omitempty"`
}

// File is a downloadable file. The checksums are lowercase hex. SHA256 is empty
// if the Upstream publishes none for it or WithChecksums has yet to add it.
// SHA512 is only there for an Upstream that publishes that one instead. For
// RustSite, WithChecksums adds the URL too.
type File struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	SHA512 string `json:"sha512,omitempty"`
}

// Releases returns every installable release, newest version first.
// Prereleases, moving tags and releases with none of the Recipe's files are
// left out, except that a Recipe can have versions such as "2.0.0-rc.1" count: see
// recipe.GitHub. For RustSite, a file may turn out not to exist: see WithChecksums.
func (c Client) Releases(ctx context.Context, r recipe.Recipe) ([]Release, error) {
	var releases []Release
	var err error
	switch r.Site {
	case recipe.NodeSite:
		releases, err = c.nodeReleases(ctx, r)
	case recipe.GoSite:
		releases, err = c.goReleases(ctx, r)
	case recipe.AdoptiumSite:
		releases, err = c.adoptiumReleases(ctx, r)
	case recipe.DotnetSite:
		releases, err = c.dotnetReleases(ctx, r)
	case recipe.ZigSite:
		releases, err = c.zigReleases(ctx, r)
	case recipe.RustSite:
		releases, err = c.rustReleases(ctx, r)
	case recipe.PythonSite:
		releases, err = c.pythonReleases(ctx, r)
	default:
		releases, err = c.githubReleases(ctx, r)
	}
	if err != nil {
		return nil, fmt.Errorf("asking %s for the releases of %s: %w", host(r), r.Name, err)
	}
	slices.SortStableFunc(releases, func(a, b Release) int {
		return CompareVersions(b.Version, a.Version)
	})
	return releases, nil
}

// Release returns the given version, or ok false if Releases would not have it.
// It takes a single request for a Package on GitHub and for .NET.
func (c Client) Release(ctx context.Context, r recipe.Recipe, version string) (release Release, ok bool, err error) {
	if r.Site == "" {
		return c.githubRelease(ctx, r, version)
	}
	var releases []Release
	if r.Site == recipe.DotnetSite {
		releases, err = c.dotnetReleasesInLineOf(ctx, r, version)
	} else { // this lists every version
		releases, err = c.Releases(ctx, r)
	}
	if err != nil {
		return Release{}, false, err
	}
	i := slices.IndexFunc(releases, func(release Release) bool { return release.Version == version })
	if i < 0 {
		return Release{}, false, nil
	}
	return releases[i], true, nil
}

// WithChecksums returns release with the checksums that the Upstream publishes
// apart from its index. It asks for them only if one is missing. For RustSite, it
// also leaves out the files that turn out not to exist.
func (c Client) WithChecksums(ctx context.Context, r recipe.Recipe, release Release) (Release, error) {
	hasOwnRequest := r.Site == recipe.NodeSite || r.Site == recipe.RustSite
	if !hasOwnRequest || !slices.ContainsFunc(slices.Collect(maps.Values(release.Files)), func(f File) bool { return f.SHA256 == "" }) {
		return release, nil
	}
	fail := func(err error) (Release, error) {
		return Release{}, fmt.Errorf("asking %s for the checksums of %s %s: %w", host(r), r.Name, release.Version, err)
	}
	if r.Site == recipe.RustSite {
		files, err := c.rustFiles(ctx, r, release.Version)
		if err != nil {
			return fail(err)
		}
		release.Files = files
		return release, nil
	}
	checksums, err := c.nodeChecksums(ctx, release.Version)
	if err != nil {
		return fail(err)
	}
	release.Files = maps.Clone(release.Files)
	for platform, file := range release.Files {
		if file.SHA256 = checksums[file.Name]; file.SHA256 == "" {
			return fail(fmt.Errorf("there is none for %s", file.Name))
		}
		release.Files[platform] = file
	}
	return release, nil
}

// host is what to call r's Upstream in messages.
func host(r recipe.Recipe) string {
	if r.Site != "" {
		return string(r.Site)
	}
	return "GitHub"
}

// fileName returns the name of r's file for a platform and version.
func fileName(r recipe.Recipe, platform recipe.Platform, version string) string {
	return strings.ReplaceAll(r.Files[platform], recipe.VersionPlaceholder, version)
}

func (c Client) githubReleases(ctx context.Context, r recipe.Recipe) ([]Release, error) {
	var releases []Release
	for page, more := 1, true; more; page++ {
		var listed []githubRelease
		var err error
		listed, more, err = c.githubPage(ctx, r.GitHub.Repo, page)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.GitHub.Repo, err)
		}
		for _, l := range listed {
			if release, ok := l.release(r); ok {
				releases = append(releases, release)
			}
		}
	}
	return releases, nil
}

func (c Client) githubRelease(ctx context.Context, r recipe.Recipe, version string) (release Release, ok bool, err error) {
	tag := strings.ReplaceAll(r.GitHub.Tag, recipe.VersionPlaceholder, version)
	var found githubRelease
	_, err = c.getGitHub(ctx, fmt.Sprintf("/repos/%s/releases/tags/%s", r.GitHub.Repo, url.PathEscape(tag)), &found)
	if errors.Is(err, errNotFound) {
		return Release{}, false, nil
	}
	if err != nil {
		return Release{}, false, fmt.Errorf("asking GitHub for release %s of %s: %w", tag, r.GitHub.Repo, err)
	}
	release, ok = found.release(r)
	return release, ok, nil
}

// Content is what a download sends.
type Content struct {
	io.ReadCloser
	Size int64 // in bytes, or -1 if unknown
}

// Download starts downloading file, whose SHA256 the caller must verify. If it has
// a SHA512, reading the Content to its end fails unless it matches that.
func Download(ctx context.Context, file File) (Content, error) {
	resp, err := get(ctx, file.URL, nil)
	if err != nil {
		return Content{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Content{}, errors.Join(fmt.Errorf("downloading %s: %s", file.URL, resp.Status), resp.Body.Close())
	}
	body := resp.Body
	if file.SHA512 != "" {
		body = &verifiedBody{ReadCloser: body, hash: sha512.New(), want: file.SHA512}
	}
	return Content{body, resp.ContentLength}, nil
}

// verifiedBody fails at its end, instead of returning io.EOF, if the SHA-512 of
// what was read is not the wanted one.
type verifiedBody struct {
	io.ReadCloser
	hash hash.Hash
	want string // lowercase hex
}

func (b *verifiedBody) Read(buffer []byte) (int, error) {
	n, err := b.ReadCloser.Read(buffer)
	b.hash.Write(buffer[:n])
	if err == io.EOF {
		if got := fmt.Sprintf("%x", b.hash.Sum(nil)); got != b.want {
			err = fmt.Errorf("checksum mismatch: expected SHA-512 %s, downloaded file has %s", b.want, got)
		}
	}
	return n, err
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
	header, err := c.getGitHub(ctx, fmt.Sprintf("/repos/%s/releases?per_page=100&page=%d", repo, page), &releases)
	if err != nil {
		return nil, false, err
	}
	return releases, hasNextPage(header), nil
}

func hasNextPage(header http.Header) bool {
	return strings.Contains(header.Get("Link"), `rel="next"`)
}

var errNotFound = errors.New("unexpected response 404 Not Found")

// getGitHub asks GitHub's API for path and decodes the response into result.
func (c Client) getGitHub(ctx context.Context, path string, result any) (http.Header, error) {
	header := http.Header{"Accept": {"application/vnd.github+json"}}
	if c.GitHubToken != "" {
		header.Set("Authorization", "Bearer "+c.GitHubToken)
	}
	return getJSON(ctx, c.GitHubURL+path, header, result)
}

// getJSON decodes the response from url into result.
func getJSON(ctx context.Context, url string, header http.Header, result any) (http.Header, error) {
	resp, err := get(ctx, url, header)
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

// get requests url. The caller must check the status and close the body.
func get(ctx context.Context, url string, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if header != nil {
		req.Header = header
	}
	return http.DefaultClient.Do(req)
}

// release returns l as a release of r's Package, or ok false if it is not an
// installable one.
func (l githubRelease) release(r recipe.Recipe) (release Release, ok bool) {
	version, ok := versionFromTag(r.GitHub, l.Tag)
	if !ok || l.Prerelease || l.Draft {
		return Release{}, false
	}
	files := l.filesFor(r, version)
	return Release{Version: version, Files: files, Extra: l.extraFor(r, version)}, len(files) > 0
}

func (l githubRelease) filesFor(r recipe.Recipe, version string) map[recipe.Platform]File {
	files := map[recipe.Platform]File{}
	for platform := range r.Files {
		if file, ok := l.file(fileName(r, platform, version)); ok {
			files[platform] = file
		}
	}
	return files
}

func (l githubRelease) extraFor(r recipe.Recipe, version string) map[string]File {
	var extra map[string]File
	for path, pattern := range r.ExtraFiles {
		if file, ok := l.file(strings.ReplaceAll(pattern, recipe.VersionPlaceholder, version)); ok {
			if extra == nil {
				extra = map[string]File{}
			}
			extra[path] = file
		}
	}
	return extra
}

func (l githubRelease) file(name string) (file File, ok bool) {
	for _, asset := range l.Assets {
		if asset.Name == name {
			sha256, _ := strings.CutPrefix(asset.Digest, "sha256:")
			return File{Name: name, URL: asset.URL, SHA256: sha256}, true
		}
	}
	return File{}, false
}

// versionPattern accepts only dotted numbers, which rules out moving tags such
// as "stable" and prereleases such as "2.0.0-rc.1". It also makes a version
// safe to use as a directory name.
var versionPattern = regexp.MustCompile(`^\d{1,18}(\.\d{1,18})*$`)

// prereleasePattern accepts a version such as "2.0.0-rc.1". Unlike Semantic Versioning,
// it allows no second hyphen, as in "2.0.0-rc-1", since what follows one is often not
// part of the version. It too makes a version safe to use as a directory name.
var prereleasePattern = regexp.MustCompile(`^\d{1,18}(\.\d{1,18})*-[0-9A-Za-z]{1,18}(\.[0-9A-Za-z]{1,18})*$`)

func versionFromTag(github recipe.GitHub, tag string) (version string, ok bool) {
	prefix, suffix, _ := strings.Cut(github.Tag, recipe.VersionPlaceholder)
	version, hasPrefix := strings.CutPrefix(tag, prefix)
	version, hasSuffix := strings.CutSuffix(version, suffix)
	isVersion := versionPattern.MatchString(version) || github.PrereleaseVersions && prereleasePattern.MatchString(version)
	return version, hasPrefix && hasSuffix && isVersion
}

// CompareVersions orders the versions of Releases: it is negative if a is older
// than b, and positive if it is newer. A prerelease, such as "2.0.0-rc.1", is older than
// the version it leads to. Prereleases of the same version are in the order of Semantic
// Versioning, so "rc.10" is newer than "rc.9", but "rc10" is older than "rc9".
func CompareVersions(a, b string) int {
	a, prereleaseA, isPrereleaseA := strings.Cut(a, "-")
	b, prereleaseB, isPrereleaseB := strings.Cut(b, "-")
	byNumbers := slices.CompareFunc(strings.Split(a, "."), strings.Split(b, "."), func(x, y string) int {
		m, _ := strconv.Atoi(x)
		n, _ := strconv.Atoi(y)
		return cmp.Compare(m, n)
	})
	switch {
	case byNumbers != 0:
		return byNumbers
	case isPrereleaseA && isPrereleaseB:
		return slices.CompareFunc(strings.Split(prereleaseA, "."), strings.Split(prereleaseB, "."), comparePrereleaseParts)
	case isPrereleaseA:
		return -1
	case isPrereleaseB:
		return 1
	default:
		return 0
	}
}

// comparePrereleaseParts orders numbers by value and before words, which are in
// alphabetical order.
func comparePrereleaseParts(x, y string) int {
	m, errX := strconv.Atoi(x)
	n, errY := strconv.Atoi(y)
	switch {
	case errX == nil && errY == nil:
		return cmp.Compare(m, n)
	case errX == nil:
		return -1
	case errY == nil:
		return 1
	default:
		return cmp.Compare(x, y)
	}
}

// Major returns the first number of a version, which names its major line.
func Major(version string) string {
	version, _, _ = strings.Cut(version, "-")
	major, _, _ := strings.Cut(version, ".")
	return major
}

// Minor returns the first two numbers of a version, which name its minor line.
func Minor(version string) string {
	version, _, _ = strings.Cut(version, "-")
	major, rest, _ := strings.Cut(version, ".")
	minor, _, _ := strings.Cut(rest, ".")
	return major + "." + minor
}
