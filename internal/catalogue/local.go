package catalogue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// SharedURL is where the published file is.
const SharedURL = "https://raw.githubusercontent.com/glsorre/atomic-punch/shared-catalogue/catalogue.json"

const (
	// maxAge is how long the local copy is used before asking for a newer one.
	maxAge = time.Hour
	// refreshTimeout limits the time for that, so that a network that swallows
	// requests does not make punch hang.
	refreshTimeout = 30 * time.Second

	timeFormat = "2006-01-02 15:04"
)

// isCurrent reports whether a local copy that was last checked at the given time
// can be used without asking for a newer one.
func isCurrent(checked, now time.Time) bool {
	age := now.Sub(checked)
	return 0 <= age && age <= maxAge
}

// Refresh says when to ask for a newer Catalogue than the local copy.
type Refresh int

const (
	RefreshIfDue  Refresh = iota // if the local copy is over an hour old
	RefreshAlways                // even if it is recent
	RefreshNever                 // not even if there is no local copy, which is then an error
)

// isDue reports whether to ask for a newer Catalogue than a local copy that was
// last checked at the given time, or that cannot be read because of readErr.
func (r Refresh) isDue(checked, now time.Time, readErr error) bool {
	switch r {
	case RefreshAlways:
		return true
	case RefreshNever:
		return false
	default:
		return readErr != nil || !isCurrent(checked, now)
	}
}

// Local is this machine's copy of the published file. Its modification time is
// when it was last known to be current.
type Local struct {
	Path string
	URL  string // of the published file
	Now  func() time.Time
	// Warn tells the user about a problem that does not stop Load.
	Warn func(message string)
	// Offline, if set, is called if the published file cannot be fetched.
	Offline func()
}

// localCopy is the content of the file at Path. Keeping both in one file means
// that the ETag always belongs to the Catalogue.
type localCopy struct {
	ETag      string          `json:"etag"`
	Catalogue json.RawMessage `json:"catalogue"` // as published
}

// Load returns the Shared Catalogue. It first refreshes the local copy if that is
// due, downloading it only if it changed. If that fails, it warns and returns the
// local copy as it is.
func (l Local) Load(ctx context.Context, refresh Refresh) (Shared, error) {
	kept, etag, checked, readErr := l.read()
	if !refresh.isDue(checked, l.Now(), readErr) {
		return kept, readErr
	}
	refreshCtx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	text, newETag, err := l.download(refreshCtx, etag)
	if err == nil && text == nil { // unchanged
		if err := os.Chtimes(l.Path, l.Now(), l.Now()); err != nil {
			l.Warn(fmt.Sprintf("cannot mark the local copy of the Shared Catalogue as current: %v", err))
		}
		return kept, nil
	}
	if err != nil && ctx.Err() == nil && l.Offline != nil {
		l.Offline()
	}
	var fresh Shared
	if err == nil {
		fresh, err = parseUsable(text)
	}
	switch {
	case err == nil:
		if err := writeCopy(l.Path, localCopy{newETag, text}, l.Now()); err != nil {
			l.Warn(fmt.Sprintf("cannot keep a local copy of the Shared Catalogue: %v", err))
		}
		return fresh, nil
	case ctx.Err() != nil:
		return Shared{}, fmt.Errorf("refreshing the Shared Catalogue: %w", ctx.Err())
	case readErr == nil:
		l.Warn(fmt.Sprintf("cannot refresh the Shared Catalogue, using the local copy from %s: %v", checked.Format(timeFormat), err))
		return kept, nil
	case errors.Is(readErr, fs.ErrNotExist):
		return Shared{}, fmt.Errorf("cannot download the Shared Catalogue, and there is no local copy yet: %w", err)
	default:
		return Shared{}, fmt.Errorf("cannot download the Shared Catalogue, and the local copy is unusable (%w): %w", readErr, err)
	}
}

// read returns the local copy, its ETag and when it was last known to be current.
func (l Local) read() (shared Shared, etag string, checked time.Time, err error) {
	fail := func(err error) (Shared, string, time.Time, error) { return Shared{}, "", time.Time{}, err }
	info, err := os.Stat(l.Path)
	if err != nil {
		return fail(err)
	}
	text, err := os.ReadFile(l.Path)
	if err != nil {
		return fail(err)
	}
	var kept localCopy
	if err := json.Unmarshal(text, &kept); err != nil {
		return fail(err)
	}
	if shared, err = parseUsable(kept.Catalogue); err != nil {
		return fail(err)
	}
	return shared, kept.ETag, info.ModTime(), nil
}

// writeCopy replaces the local copy at path in one step, and has it last checked
// now. Its temporary file has a unique name, since another punch may be doing the
// same.
func writeCopy(path string, content any, now time.Time) error {
	text, err := json.Marshal(content)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, filepath.Base(path)+".*.partial")
	if err != nil {
		return err
	}
	_, err = file.Write(text)
	if err := errors.Join(err, file.Close()); err != nil {
		return errors.Join(err, os.Remove(file.Name()))
	}
	err = os.Chtimes(file.Name(), now, now)
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(file.Name()))
	}
	return nil
}

// download returns the published file and its ETag, or a nil text if it still has
// the given ETag.
func (l Local) download(ctx context.Context, etag string) (text []byte, newETag string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.URL, nil)
	if err != nil {
		return nil, "", err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && etag != "" {
		return nil, "", nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("downloading %s: %s", l.URL, resp.Status)
	}
	text, err = io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("downloading %s: %w", l.URL, err)
	}
	return text, resp.Header.Get("ETag"), nil
}

// parseUsable is Parse, but also fails if the file lacks what Publish always
// writes.
func parseUsable(text []byte) (Shared, error) {
	shared, err := Parse(text)
	if err != nil {
		return Shared{}, err
	}
	if len(shared.Packages) == 0 {
		return Shared{}, errors.New("the Shared Catalogue has no Packages")
	}
	for name, p := range shared.Packages {
		for _, release := range p.Releases {
			files := slices.AppendSeq(slices.Collect(maps.Values(release.Files)), maps.Values(release.Extra))
			for _, file := range files {
				if file.SHA256 == "" {
					return Shared{}, fmt.Errorf("the Shared Catalogue has no checksum for %s %s", name, release.Version)
				}
			}
		}
	}
	return shared, nil
}
