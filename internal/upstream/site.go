package upstream

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"

	"github.com/glsorre/atomic-punch/internal/recipe"
)

const (
	// NodeURL is the base URL of Node's releases.
	NodeURL = "https://nodejs.org/dist"
	// GoURL is the base URL of Go's releases.
	GoURL = "https://go.dev/dl"
	// AdoptiumURL is the base URL of Adoptium's API, which lists the releases of
	// Eclipse Temurin.
	AdoptiumURL = "https://api.adoptium.net/v3"
	// DotnetURL is the base URL of Microsoft's metadata on the releases of .NET.
	DotnetURL = "https://builds.dotnet.microsoft.com/dotnet/release-metadata"
	// ZigURL is the base URL of Zig's releases.
	ZigURL = "https://ziglang.org/download"
	// RustURL is the base URL of Rust's releases.
	RustURL = "https://static.rust-lang.org"
	// PythonURL is the base URL of Astral's index of python-build-standalone.
	PythonURL = "https://raw.githubusercontent.com/astral-sh/versions/main/v1"
)

// nodeFiles is what Node's index calls the archive for each platform.
var nodeFiles = map[recipe.Platform]string{
	recipe.MacOSARM64: "osx-arm64-tar",
	recipe.LinuxX8664: "linux-x64",
	recipe.LinuxARM64: "linux-arm64",
}

// nodeReleases returns Node's releases in the order of its index. Their files
// have no checksums yet: those take a request per release.
func (c Client) nodeReleases(ctx context.Context, r recipe.Recipe) ([]Release, error) {
	var index []struct {
		Version string   `json:"version"`
		LTS     any      `json:"lts"` // the line's code name, or false
		Files   []string `json:"files"`
	}
	if _, err := getJSON(ctx, c.NodeURL+"/index.json", nil, &index); err != nil {
		return nil, err
	}
	var releases []Release
	for _, listed := range index {
		version := strings.TrimPrefix(listed.Version, "v")
		if !versionPattern.MatchString(version) {
			continue
		}
		files := map[recipe.Platform]File{}
		for platform := range r.Files {
			if slices.Contains(listed.Files, nodeFiles[platform]) {
				name := fileName(r, platform, version)
				files[platform] = File{Name: name, URL: c.NodeURL + "/" + listed.Version + "/" + name}
			}
		}
		if len(files) > 0 {
			_, isLTS := listed.LTS.(string)
			releases = append(releases, Release{Version: version, LTS: isLTS, Files: files})
		}
	}
	return releases, nil
}

// nodeChecksums returns the checksum of every file of a Node release, by name.
func (c Client) nodeChecksums(ctx context.Context, version string) (map[string]string, error) {
	body, err := getBody(ctx, c.NodeURL+"/v"+version+"/SHASUMS256.txt")
	if err != nil {
		return nil, err
	}
	defer body.Close()
	checksums := map[string]string{}
	lines := bufio.NewScanner(body)
	for lines.Scan() {
		if fields := strings.Fields(lines.Text()); len(fields) == 2 {
			checksums[fields[1]] = fields[0]
		}
	}
	return checksums, lines.Err()
}

// getBody returns the body of the response from url, which the caller must close. It
// fails for any status but 200.
func getBody(ctx context.Context, url string) (io.ReadCloser, error) {
	resp, err := get(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Join(fmt.Errorf("unexpected response %s", resp.Status), resp.Body.Close())
	}
	return resp.Body, nil
}

// goReleases returns Go's releases in the order of its index.
func (c Client) goReleases(ctx context.Context, r recipe.Recipe) ([]Release, error) {
	var index []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
		Files   []struct {
			Name   string `json:"filename"`
			SHA256 string `json:"sha256"`
		} `json:"files"`
	}
	if _, err := getJSON(ctx, c.GoURL+"/?mode=json&include=all", nil, &index); err != nil {
		return nil, err
	}
	var releases []Release
	for _, listed := range index {
		version := strings.TrimPrefix(listed.Version, "go")
		if !listed.Stable || !versionPattern.MatchString(version) {
			continue
		}
		files := map[recipe.Platform]File{}
		for platform := range r.Files {
			name := fileName(r, platform, version)
			for _, file := range listed.Files {
				if file.Name == name {
					files[platform] = File{Name: name, URL: c.GoURL + "/" + name, SHA256: file.SHA256}
				}
			}
		}
		if len(files) > 0 {
			releases = append(releases, Release{Version: version, Files: files})
		}
	}
	return releases, nil
}

// adoptiumQuery selects the usual builds of the JDK. The newest build of a
// version comes first.
var adoptiumQuery = url.Values{
	"vendor":       {"eclipse"},
	"image_type":   {"jdk"},
	"heap_size":    {"normal"},
	"jvm_impl":     {"hotspot"},
	"project":      {"jdk"},
	"release_type": {"ga"},
	"sort_order":   {"DESC"},
	"page_size":    {"20"}, // the most it allows
}.Encode()

// adoptiumReleases returns Temurin's releases from Java 9 on; those before have
// versions of another form. A version leaves out the build number, as in
// "25.0.5.1" for "jdk-25.0.5.1+2", since a version is rarely built twice. If it
// is, the newest build with a file for a platform counts.
func (c Client) adoptiumReleases(ctx context.Context, r recipe.Recipe) ([]Release, error) {
	var lines struct {
		LTS []int `json:"available_lts_releases"`
	}
	if _, err := getJSON(ctx, c.AdoptiumURL+"/info/available_releases", nil, &lines); err != nil {
		return nil, err
	}
	var releases []Release
	indexes := map[string]int{} // in releases, by version
	for page, more := 0, true; more; page++ {
		var listed []adoptiumRelease
		header, err := getJSON(ctx, fmt.Sprintf("%s/assets/version/%s?%s&page=%d", c.AdoptiumURL, url.PathEscape("[9,)"), adoptiumQuery, page), nil, &listed)
		if err != nil {
			return nil, err
		}
		more = hasNextPage(header)
		for _, l := range listed {
			name, _ := strings.CutPrefix(l.Name, "jdk-")
			version, _, hasBuild := strings.Cut(name, "+")
			if !hasBuild || !versionPattern.MatchString(version) {
				continue
			}
			files := l.filesFor(r, version)
			if len(files) == 0 {
				continue
			}
			if i, ok := indexes[version]; ok {
				maps.Copy(files, releases[i].Files) // the newer build's take precedence
				releases[i].Files = files
				continue
			}
			major, _ := strconv.Atoi(Major(version))
			indexes[version] = len(releases)
			releases = append(releases, Release{Version: version, LTS: slices.Contains(lines.LTS, major), Files: files})
		}
	}
	return releases, nil
}

type adoptiumRelease struct {
	Name     string `json:"release_name"` // such as "jdk-25.0.5.1+2"
	Binaries []struct {
		Package struct {
			Name   string `json:"name"`
			URL    string `json:"link"`
			SHA256 string `json:"checksum"`
		} `json:"package"`
	} `json:"binaries"`
}

func (l adoptiumRelease) filesFor(r recipe.Recipe, version string) map[recipe.Platform]File {
	files := map[recipe.Platform]File{}
	for platform := range r.Files {
		pattern := fileName(r, platform, version)
		for _, binary := range l.Binaries {
			if ok, _ := path.Match(pattern, binary.Package.Name); ok {
				files[platform] = File{Name: binary.Package.Name, URL: binary.Package.URL, SHA256: binary.Package.SHA256}
			}
		}
	}
	return files
}

// dotnetReleases returns the SDKs of every line of .NET, such as 10.0. It asks for
// the lines at the same time, since there are many.
func (c Client) dotnetReleases(ctx context.Context, r recipe.Recipe) ([]Release, error) {
	var index struct {
		Lines []struct {
			Name string `json:"channel-version"`
		} `json:"releases-index"`
	}
	if _, err := getJSON(ctx, c.DotnetURL+"/releases-index.json", nil, &index); err != nil {
		return nil, err
	}
	lines := make([][]Release, len(index.Lines))
	errs := make([]error, len(index.Lines))
	var wait sync.WaitGroup
	for i, line := range index.Lines {
		wait.Go(func() {
			var err error
			if lines[i], err = c.dotnetLineReleases(ctx, r, line.Name); err != nil {
				errs[i] = fmt.Errorf("line %s: %w", line.Name, err)
			}
		})
	}
	wait.Wait()
	return slices.Concat(lines...), errors.Join(errs...)
}

// dotnetReleasesInLineOf returns the SDKs of the line that a version belongs to, or none if
// there is no such line.
func (c Client) dotnetReleasesInLineOf(ctx context.Context, r recipe.Recipe, version string) ([]Release, error) {
	numbers := strings.Split(version, ".")
	if len(numbers) < 3 || !versionPattern.MatchString(version) {
		return nil, nil
	}
	line := numbers[0] + "." + numbers[1]
	releases, err := c.dotnetLineReleases(ctx, r, line)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("asking %s for the releases of %s %s: %w", host(r), r.Name, line, err)
	}
	return releases, nil
}

// dotnetLineReleases returns the SDKs of one line. A version is that of the SDK, not of the
// runtime in it. Often, several SDKs come with one release of the runtime.
func (c Client) dotnetLineReleases(ctx context.Context, r recipe.Recipe, line string) ([]Release, error) {
	var listed struct {
		Type     string `json:"release-type"`
		Phase    string `json:"support-phase"`
		Releases []struct {
			SDKs []struct {
				Version string `json:"version"`
				Files   []struct {
					Name   string `json:"name"`
					URL    string `json:"url"`
					SHA512 string `json:"hash"`
				} `json:"files"`
			} `json:"sdks"` // null for some releases of 2019 and before, which are left out
		} `json:"releases"`
	}
	if _, err := getJSON(ctx, c.DotnetURL+"/"+url.PathEscape(line)+"/releases.json", nil, &listed); err != nil {
		return nil, err
	}
	var releases []Release
	for _, release := range listed.Releases {
		for _, sdk := range release.SDKs {
			if !versionPattern.MatchString(sdk.Version) {
				continue
			}
			files := map[recipe.Platform]File{}
			for platform := range r.Files {
				name := fileName(r, platform, sdk.Version)
				for _, file := range sdk.Files {
					if file.Name != name {
						continue
					}
					if file.SHA512 == "" { // it must not pass for one that has none
						return nil, fmt.Errorf("there is no checksum for %s of %s", name, sdk.Version)
					}
					files[platform] = File{Name: name, URL: file.URL, SHA512: strings.ToLower(file.SHA512)}
				}
			}
			if len(files) > 0 {
				releases = append(releases, Release{Version: sdk.Version, LTS: listed.Type == "lts", EndOfLife: listed.Phase == "eol", Files: files})
			}
		}
	}
	return releases, nil
}

// zigReleases returns Zig's releases in no particular order. Its index also has the
// development build, which is called "master" instead of a version.
func (c Client) zigReleases(ctx context.Context, r recipe.Recipe) ([]Release, error) {
	// A release has a file for each platform, and other details such as its date.
	var index map[string]map[string]json.RawMessage
	if _, err := getJSON(ctx, c.ZigURL+"/index.json", nil, &index); err != nil {
		return nil, err
	}
	var releases []Release
	for version, details := range index {
		if !versionPattern.MatchString(version) {
			continue
		}
		files := map[recipe.Platform]File{}
		for _, detail := range details {
			var file struct {
				URL    string `json:"tarball"`
				SHA256 string `json:"shasum"`
			}
			if json.Unmarshal(detail, &file) != nil {
				continue // not a file
			}
			for platform := range r.Files {
				if name := fileName(r, platform, version); path.Base(file.URL) == name {
					files[platform] = File{Name: name, URL: file.URL, SHA256: file.SHA256}
				}
			}
		}
		if len(files) > 0 {
			releases = append(releases, Release{Version: version, Files: files})
		}
	}
	return releases, nil
}

// rustManifestPattern finds the version in the address of a stable release's
// manifest. Others are for nightly and beta builds, or have names that move, such
// as "channel-rust-1.101.toml" for the newest 1.101.x.
var rustManifestPattern = regexp.MustCompile(`/channel-rust-(\d+\.\d+\.\d+)\.toml$`)

// rustReleases returns Rust's releases in no particular order. Their files have
// only names yet, one for every platform: what a release really has takes a request
// for its manifest, of almost 1 MB.
func (c Client) rustReleases(ctx context.Context, r recipe.Recipe) ([]Release, error) {
	body, err := getBody(ctx, c.RustURL+"/manifests.txt")
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var releases []Release
	listed := map[string]bool{} // some are listed again under another date
	lines := bufio.NewScanner(body)
	for lines.Scan() {
		match := rustManifestPattern.FindStringSubmatch(lines.Text())
		if match == nil || !versionPattern.MatchString(match[1]) || listed[match[1]] {
			continue
		}
		version := match[1]
		listed[version] = true
		files := map[recipe.Platform]File{}
		for platform := range r.Files {
			files[platform] = File{Name: fileName(r, platform, version)}
		}
		releases = append(releases, Release{Version: version, Files: files})
	}
	return releases, lines.Err()
}

// rustFiles returns the files that a Rust release has according to its manifest.
func (c Client) rustFiles(ctx context.Context, r recipe.Recipe, version string) (map[recipe.Platform]File, error) {
	body, err := getBody(ctx, c.RustURL+"/dist/channel-rust-"+version+".toml")
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var manifest struct {
		Packages struct {
			Rust struct { // the combined archives
				Targets map[string]struct {
					URL      string `toml:"url"` // "" if there is no build
					SHA256   string `toml:"hash"`
					XZURL    string `toml:"xz_url"`
					XZSHA256 string `toml:"xz_hash"`
				} `toml:"target"`
			} `toml:"rust"`
		} `toml:"pkg"`
	}
	if _, err := toml.NewDecoder(body).Decode(&manifest); err != nil {
		return nil, err
	}
	files := map[recipe.Platform]File{}
	for platform := range r.Files {
		name := fileName(r, platform, version)
		for _, target := range manifest.Packages.Rust.Targets {
			for _, file := range []File{
				{Name: name, URL: target.URL, SHA256: target.SHA256},
				{Name: name, URL: target.XZURL, SHA256: target.XZSHA256},
			} {
				if path.Base(file.URL) != name {
					continue
				}
				if file.SHA256 == "" { // it must not pass for one that has none
					return nil, fmt.Errorf("there is none for %s", name)
				}
				files[platform] = file
			}
		}
	}
	return files, nil
}

// pythonBuild is a line of the index of python-build-standalone.
type pythonBuild struct {
	Version string `json:"version"` // with the date of the build, such as "3.14.11+20261215"
	Files   []struct {
		URL    string `json:"url"`
		SHA256 string `json:"sha256"`
	} `json:"artifacts"`
}

// pythonReleases returns the versions of CPython that python-build-standalone has
// built, in no particular order. A version is often built again, under another date.
// It is returned once, and for each platform the newest build with a file counts.
func (c Client) pythonReleases(ctx context.Context, r recipe.Recipe) ([]Release, error) {
	body, err := getBody(ctx, c.PythonURL+"/python-build-standalone.ndjson")
	if err != nil {
		return nil, err
	}
	defer body.Close()
	type datedFile struct {
		File
		date string // such as "20261215"
	}
	newest := map[string]map[recipe.Platform]datedFile{} // by version
	// The index is over 20 MB, so only one line of it is kept in memory at a time.
	for lines := json.NewDecoder(body); ; {
		var build pythonBuild
		if err := lines.Decode(&build); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		version, date, _ := strings.Cut(build.Version, "+")
		if !versionPattern.MatchString(version) {
			continue
		}
		files, err := build.filesFor(r, version)
		if err != nil {
			return nil, err
		}
		for platform, file := range files {
			if newest[version] == nil {
				newest[version] = map[recipe.Platform]datedFile{}
			}
			if date > newest[version][platform].date {
				newest[version][platform] = datedFile{file, date}
			}
		}
	}
	var releases []Release
	for version, dated := range newest {
		files := map[recipe.Platform]File{}
		for platform, file := range dated {
			files[platform] = file.File
		}
		releases = append(releases, Release{Version: version, Files: files})
	}
	return releases, nil
}

func (b pythonBuild) filesFor(r recipe.Recipe, version string) (map[recipe.Platform]File, error) {
	files := map[recipe.Platform]File{}
	for _, file := range b.Files {
		name, err := url.PathUnescape(path.Base(file.URL)) // the "+" is escaped
		if err != nil {
			return nil, err
		}
		for platform := range r.Files {
			if ok, _ := path.Match(fileName(r, platform, version), name); !ok {
				continue
			}
			if file.SHA256 == "" { // it must not pass for one that has none
				return nil, fmt.Errorf("there is no checksum for %s", name)
			}
			files[platform] = File{Name: name, URL: file.URL, SHA256: file.SHA256}
		}
	}
	return files, nil
}
