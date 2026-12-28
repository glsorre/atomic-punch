// Package wanted keeps the Wanted List, the user's record of which Packages
// they asked for and the Track of each.
package wanted

import (
	"fmt"
	"regexp"
	"strings"
)

// Track is the range of versions that a Package follows, as the user writes it:
// Latest, a release line such as "22" or "22.3", or an exact version. Three or
// more numbers make an exact version, and so does a prerelease such as "22.3.0-rc.1";
// fewer make a line, which includes a version of just those numbers and its
// prereleases.
type Track string

// Latest is the Track of the newest release, or of the newest LTS one if the
// Upstream has those. Includes cannot tell, so callers must see to that.
const Latest Track = "latest"

var versionPattern = regexp.MustCompile(`^\d+(\.\d+)*(-[0-9A-Za-z]+(\.[0-9A-Za-z]+)*)?$`)

// ParseTrack reads a Track as the user writes it.
func ParseTrack(text string) (Track, error) {
	if t := Track(text); t == Latest || versionPattern.MatchString(text) {
		return t, nil
	}
	return "", fmt.Errorf("%q is not a version: use one such as 22.3.0, a release line such as 22, or %s", text, Latest)
}

// IsExact reports whether the Track is one exact version.
func (t Track) IsExact() bool {
	return strings.Count(string(t), ".") >= 2 || strings.Contains(string(t), "-")
}

// Includes reports whether version is within the Track.
func (t Track) Includes(version string) bool {
	switch {
	case t == Latest || string(t) == version:
		return true
	case t.IsExact():
		return false
	default:
		return strings.HasPrefix(version, string(t)+".") || strings.HasPrefix(version, string(t)+"-")
	}
}

// String describes the Track to the user, with a release line as "22.x".
func (t Track) String() string {
	if t == Latest || t.IsExact() {
		return string(t)
	}
	return string(t) + ".x"
}
