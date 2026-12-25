package wanted

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/BurntSushi/toml"
)

// List is the Wanted List in the TOML file at Path, which need not exist. Its
// "packages" table maps each Package's name to its Track. The file also holds the
// user's settings (see settings.go), and they may edit it, so changes leave
// everything else in it as it is.
type List struct {
	Path string
}

// Has reports whether the Package called name is on the list.
func (l List) Has(name string) (bool, error) {
	_, data, err := l.read()
	if err != nil {
		return false, err
	}
	packages, _ := data[packagesKey].(map[string]any)
	_, ok := packages[name]
	return ok, nil
}

// Names returns the names of all Packages on the list, in order. An empty list
// must have its packages table, so that a missing or mistyped one does not pass
// for a wish to have no Packages.
func (l List) Names() ([]string, error) {
	text, data, err := l.read()
	if err != nil {
		return nil, err
	}
	names := slices.Sorted(maps.Keys(data[packagesKey].(map[string]any)))
	if len(names) == 0 {
		var written map[string]any // without the table that read adds
		if _, err := toml.Decode(text, &written); err != nil {
			return nil, err
		}
		if written[packagesKey] == nil {
			return nil, fmt.Errorf("there is no Wanted List: %s is missing or has no [%s] heading", l.Path, packagesKey)
		}
	}
	return names, nil
}

// Track returns the Track of the Package called name, which must be on the list.
func (l List) Track(name string) (Track, error) {
	_, data, err := l.read()
	if err != nil {
		return "", err
	}
	value, ok := data[packagesKey].(map[string]any)[name]
	if !ok {
		return "", fmt.Errorf("%s is not on the Wanted List %s, so it has no Track", name, l.Path)
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("the Track of %s in the Wanted List %s must be a string, such as \"22\"", name, l.Path)
	}
	track, err := ParseTrack(text)
	if err != nil {
		return "", fmt.Errorf("the Track of %s in the Wanted List %s: %w", name, l.Path, err)
	}
	return track, nil
}

// Set prepares to give the Package called name a Track, adding it if needed.
func (l List) Set(name string, track Track) (*Change, error) {
	return l.change(func(text string) string {
		return setEntry(text, name, string(track))
	}, func(packages map[string]any) {
		packages[name] = string(track)
	})
}

// Remove prepares to delete the Package called name, if it is on the list.
func (l List) Remove(name string) (*Change, error) {
	return l.change(func(text string) string {
		return removeEntry(text, name)
	}, func(packages map[string]any) {
		delete(packages, name)
	})
}

const packagesKey = "packages"

func (l List) read() (text string, data map[string]any, err error) {
	content, err := os.ReadFile(l.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", nil, fmt.Errorf("reading the Wanted List: %w", err)
	}
	text = string(content)
	data, err = decode(text)
	if err != nil {
		return "", nil, fmt.Errorf("invalid Wanted List %s: %w", l.Path, err)
	}
	return text, data, nil
}

// decode reads a TOML document, which always gets a packages table.
func decode(text string) (map[string]any, error) {
	data := map[string]any{}
	if _, err := toml.Decode(text, &data); err != nil {
		return nil, err
	}
	if data[packagesKey] == nil {
		data[packagesKey] = map[string]any{}
	}
	if _, ok := data[packagesKey].(map[string]any); !ok {
		return nil, fmt.Errorf("%s must be a table", packagesKey)
	}
	return data, nil
}

// change stages the text that edit makes of the file. It accepts that text only
// if its data differs from before in just the way that apply says.
func (l List) change(edit func(text string) string, apply func(packages map[string]any)) (*Change, error) {
	before, want, err := l.read()
	if err != nil {
		return nil, err
	}
	after := edit(before)
	apply(want[packagesKey].(map[string]any))
	// Compared as Go syntax, which has maps in key order and NaN equal to itself.
	if got, err := decode(after); err != nil || fmt.Sprintf("%#v", got) != fmt.Sprintf("%#v", want) {
		return nil, fmt.Errorf("cannot edit the Wanted List %s: write its Packages as lines below a [%s] heading", l.Path, packagesKey)
	}
	if after == before {
		return &Change{}, nil
	}
	change, err := l.stage(after)
	if err != nil {
		return nil, fmt.Errorf("changing the Wanted List: %w", err)
	}
	return change, nil
}

// stage writes text next to the file it is to replace.
func (l List) stage(text string) (*Change, error) {
	// The file may be a symlink into a directory that the user keeps in git.
	path, mode := l.Path, fs.FileMode(0o644)
	if _, err := os.Lstat(path); err == nil {
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		mode = info.Mode().Perm()
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".punch.toml-*")
	if err != nil {
		return nil, err
	}
	change := &Change{staged: file.Name(), path: path}
	_, err = file.WriteString(text)
	if err := errors.Join(err, file.Chmod(mode), file.Sync(), file.Close()); err != nil {
		change.Discard()
		return nil, err
	}
	return change, nil
}

// Change is a prepared change to a List. All that can be known to go wrong has
// been ruled out, so that Commit is unlikely to fail.
type Change struct {
	staged, path string // both empty if there is nothing to change
}

// Commit puts the Change into effect in one step.
func (c *Change) Commit() error {
	if c.staged == "" {
		return nil
	}
	if err := os.Rename(c.staged, c.path); err != nil {
		return fmt.Errorf("changing the Wanted List: %w", err)
	}
	c.staged = ""
	return nil
}

// Discard drops the Change unless it was committed.
func (c *Change) Discard() {
	if c.staged != "" {
		os.Remove(c.staged)
		c.staged = ""
	}
}
