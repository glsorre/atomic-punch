package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// recordedChecksum is an entry of the checksum record, which has one for every
// file ever installed, by "<Source>/<file name>". An entry outlives its Package,
// and stands in when no checksum is published (any more), so that a file swapped
// later is noticed.
type recordedChecksum struct {
	SHA256 string `json:"sha256"`
	// Published is false if the checksum is only that of the file first seen. It
	// is true for one computed from a file that matched another published checksum.
	Published bool `json:"published"`
}

func (s Store) checksumsFile() string { return filepath.Join(s.Root, "checksums.json") }

func checksumKey(r Release) string { return r.Source + "/" + r.FileName }

// oldChecksumKey is the key that was used before there were Personal Catalogues.
// It does not tell Upstreams apart, so it is of no use for a Recipe from there.
func oldChecksumKey(r Release) string { return r.Name + "/" + r.Version + "/" + r.FileName }

func (s Store) readChecksums() (map[string]recordedChecksum, error) {
	recorded := map[string]recordedChecksum{}
	text, err := os.ReadFile(s.checksumsFile())
	if errors.Is(err, fs.ErrNotExist) {
		return recorded, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(text, &recorded); err != nil {
		return nil, fmt.Errorf("reading the recorded checksums in %s: %w", s.checksumsFile(), err)
	}
	return recorded, nil
}

// applyRecord returns r with the checksum recorded for its file, if any, in place
// of a missing published one. A published one that differs from a first seen one
// is an error, but it may replace one published earlier: whoever publishes them
// has the say. isRecorded reports whether r now has the recorded one.
func (s Store) applyRecord(r Release) (_ Release, isRecorded bool, err error) {
	checksums, err := s.readChecksums()
	if err != nil {
		return Release{}, false, err
	}
	recorded, ok := checksums[checksumKey(r)]
	if !ok && r.Origin == "" {
		recorded, ok = checksums[oldChecksumKey(r)]
	}
	switch {
	case !ok:
		return r, false, nil
	case r.SHA256 == "" || r.SHA256 == recorded.SHA256:
		r.SHA256 = recorded.SHA256
		return r, true, nil
	case !recorded.Published:
		return Release{}, false, s.mismatchWithRecord(r, recorded.SHA256, "the published one is "+r.SHA256)
	default:
		return r, false, nil
	}
}

func (s Store) mismatchWithRecord(r Release, recorded, found string) error {
	return fmt.Errorf("checksum mismatch: SHA-256 %s was recorded for %s in %s, but %s; the file may have been swapped",
		recorded, checksumKey(r), s.checksumsFile(), found)
}

// recordChecksum records r.SHA256. The caller must have locked the Store.
func (s Store) recordChecksum(r Release, published bool) error {
	recorded, err := s.readChecksums()
	if err != nil {
		return err
	}
	recorded[checksumKey(r)] = recordedChecksum{r.SHA256, published}
	text, err := json.MarshalIndent(recorded, "", "  ")
	if err != nil {
		return err
	}
	staged := filepath.Join(s.stagingDir(), "checksums")
	if err := os.WriteFile(staged, append(text, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(staged, s.checksumsFile())
}
