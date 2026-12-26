package upstream

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/glsorre/atomic-punch/internal/recipe"
)

const (
	// NodeURL is the base URL of Node's releases.
	NodeURL = "https://nodejs.org/dist"
	// GoURL is the base URL of Go's releases.
	GoURL = "https://go.dev/dl"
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
	resp, err := get(ctx, c.NodeURL+"/v"+version+"/SHASUMS256.txt", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected response %s", resp.Status)
	}
	checksums := map[string]string{}
	lines := bufio.NewScanner(resp.Body)
	for lines.Scan() {
		if fields := strings.Fields(lines.Text()); len(fields) == 2 {
			checksums[fields[1]] = fields[0]
		}
	}
	return checksums, lines.Err()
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
