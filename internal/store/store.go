// Package store manages the Packages on disk:
//
//	<root>/punch.toml                  the Wanted List
//	<root>/packages/<name>/<version>/  one directory per version: the active one
//	                                   and at most one previous one
//	<root>/packages/<name>/current     link to the active version
//	<root>/bin/<command>               link to the active version's command
//	<root>/share/                      links to the active versions' man pages and
//	                                   completions (see share.go)
//	<root>/staging/                    work in progress, emptied by each change
//
// Each version directory has a .punch directory with a link to every command
// (see metadata.go). The links in bin lead there through current, so they are
// the same for every version, wherever it keeps its commands.
//
// A version directory only ever appears complete and verified. The current link
// is the only record of which version is active, and switching it switches all
// of a Package's commands, man pages and completions at once.
package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/wanted"
)

// Store is a directory of installed Packages, normally ~/.punch. It is created
// on demand.
type Store struct {
	Root string
	// Warn tells the user about a problem that does not stop an Install or
	// Remove, which need it set.
	Warn func(message string)
}

// PackageVersion is one version of a Package.
type PackageVersion struct {
	Name    string
	Version string
}

// Release is a version of a Package as its Upstream publishes it for one
// platform.
type Release struct {
	PackageVersion
	FileName string // tells an archive from a bare executable
	SHA256   string
	Commands map[string]string // each command's path within the Package
	// The rest is as in recipe.Recipe.
	Man                 []string
	Completions         map[string]map[recipe.Shell]string
	GenerateCompletions map[string][]string
}

// BinDir is the directory that belongs on the user's PATH.
func (s Store) BinDir() string { return filepath.Join(s.Root, "bin") }

func (s Store) packagesDir() string { return filepath.Join(s.Root, "packages") }

func (s Store) stagingDir() string { return filepath.Join(s.Root, "staging") }

func (s Store) packageDir(name string) string { return filepath.Join(s.packagesDir(), name) }

func (s Store) versionDir(p PackageVersion) string {
	return filepath.Join(s.packageDir(p.Name), p.Version)
}

func (s Store) wantedList() wanted.List {
	return wanted.List{Path: filepath.Join(s.Root, "punch.toml")}
}

const currentName = "current"

func (s Store) currentLink(name string) string {
	return filepath.Join(s.packageDir(name), currentName)
}

// Install makes r the active version of its Package and records track in the
// Wanted List. It calls download only if that version is not on disk intact, and
// rejects content that does not match r.SHA256. The version that was active
// becomes the only previous one kept. On failure the active version and the
// Wanted List stay as they were.
func (s Store) Install(ctx context.Context, r Release, track wanted.Track, download func() (io.ReadCloser, error)) error {
	done, err := s.begin()
	if err != nil {
		return err
	}
	defer done()
	if err := s.checkCommandsAreFree(r); err != nil {
		return err
	}
	// Find out before the download if the Wanted List cannot be changed. The
	// change is made anew after it, since the user may edit the file meanwhile.
	change, err := s.wantedList().Set(r.Name, track)
	if err != nil {
		return err
	}
	change.Discard()

	var tree string
	if !s.isIntact(r) {
		if tree, err = s.fetch(ctx, r, download); err != nil {
			return err
		}
	}
	if err := s.activate(r, tree, track); err != nil {
		return errors.Join(err, s.removeDeadLinks(s.BinDir(), r.Name))
	}
	return nil
}

// Remove deletes every version of the Package called name, its links and its
// Wanted List entry. On failure they all stay as they were.
func (s Store) Remove(name string) error {
	if err := recipe.CheckName(name); err != nil {
		return err
	}
	done, err := s.begin()
	if err != nil {
		return err
	}
	defer done()
	if _, err := os.Lstat(s.currentLink(name)); errors.Is(err, fs.ErrNotExist) {
		if listed, err := s.wantedList().Has(name); err == nil && listed {
			return fmt.Errorf("%s is not installed; to stop wanting it, delete its line from %s", name, s.wantedList().Path)
		}
		return fmt.Errorf("%s is not installed", name)
	} else if err != nil {
		return err
	}
	change, err := s.wantedList().Remove(name)
	if err != nil {
		return err
	}
	defer change.Discard()

	// Moving the files away disables all the links at once.
	dir := s.packageDir(name)
	removed := filepath.Join(s.stagingDir(), "removed")
	if err := os.Rename(dir, removed); err != nil {
		return err
	}
	if err := change.Commit(); err != nil {
		return errors.Join(err, os.Rename(removed, dir))
	}
	// The Package is gone, so this is too late to fail.
	for _, linksDir := range []string{s.BinDir(), s.ShareDir()} {
		if err := s.removeDeadLinks(linksDir, name); err != nil {
			s.Warn(fmt.Sprintf("not all links of %s are removed: %v", name, err))
		}
	}
	if err := os.RemoveAll(removed); err != nil {
		s.Warn(fmt.Sprintf("not all files of %s are deleted: %v", name, err))
	}
	return nil
}

// begin starts a change to the Store, with an empty staging directory. The
// caller must call done at the end.
func (s Store) begin() (done func(), err error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	// A punch that was killed leaves its work behind.
	if err := os.RemoveAll(s.stagingDir()); err != nil {
		return nil, errors.Join(err, unlock())
	}
	if err := os.Mkdir(s.stagingDir(), 0o755); err != nil {
		return nil, errors.Join(err, unlock())
	}
	return func() {
		os.RemoveAll(s.stagingDir())
		unlock()
	}, nil
}

// lock keeps other punch processes from changing the Store. The system releases
// it if this process dies.
func (s Store) lock() (unlock func() error, err error) {
	if err := os.MkdirAll(s.Root, 0o755); err != nil {
		return nil, err
	}
	dir, err := os.Open(s.Root)
	if err != nil {
		return nil, err
	}
	err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		err = errors.New("another punch is changing your Packages; try again when it is done")
	}
	if err != nil {
		return nil, errors.Join(err, dir.Close())
	}
	return dir.Close, nil
}

// fetch downloads r and unpacks it in the staging directory. The tree it returns
// is verified and complete.
func (s Store) fetch(ctx context.Context, r Release, download func() (io.ReadCloser, error)) (tree string, err error) {
	content, err := download()
	if err != nil {
		return "", err
	}
	defer content.Close()
	file := filepath.Join(s.stagingDir(), "download")
	gotSHA256, err := save(file, content)
	if err != nil {
		return "", err
	}
	if gotSHA256 != r.SHA256 {
		return "", fmt.Errorf("checksum mismatch: expected SHA-256 %s, downloaded file has %s", r.SHA256, gotSHA256)
	}

	unpacked := filepath.Join(s.stagingDir(), "unpacked")
	if err := os.Mkdir(unpacked, 0o755); err != nil {
		return "", err
	}
	tree, err = unpack(ctx, file, r.FileName, unpacked, r.Name)
	if err != nil {
		return "", err
	}
	if err := checkCommandsRun(tree, r.Commands); err != nil {
		return "", err
	}
	if err := s.writeMetadata(ctx, tree, r); err != nil {
		return "", err
	}
	return tree, nil
}

// place moves a fetched tree to where p belongs. A copy that is there already
// is moved away, so that it is never half deleted while active, and undo brings
// it back.
func (s Store) place(tree string, p PackageVersion) (undo func() error, err error) {
	dir := s.versionDir(p)
	if err := os.MkdirAll(s.packageDir(p.Name), 0o755); err != nil {
		return nil, err
	}
	replaced := filepath.Join(s.stagingDir(), "replaced")
	restore := func() error { return os.Rename(replaced, dir) }
	if err := os.Rename(dir, replaced); errors.Is(err, fs.ErrNotExist) {
		restore = func() error { return nil }
	} else if err != nil {
		return nil, err
	}
	if err := os.Rename(tree, dir); err != nil {
		return nil, errors.Join(err, restore())
	}
	return func() error {
		if err := os.Rename(dir, filepath.Join(s.stagingDir(), "undone")); err != nil {
			return err
		}
		return restore()
	}, nil
}

// save writes content to path and returns its SHA-256.
func save(path string, content io.Reader) (string, error) {
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(file, hash), content)
	if err := errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func checkCommandsRun(tree string, commands map[string]string) error {
	for _, command := range slices.Sorted(maps.Keys(commands)) {
		path := commands[command]
		info, err := os.Stat(filepath.Join(tree, path))
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the Recipe's %s command is missing: the Package has no %s", command, path)
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
			return fmt.Errorf("the Recipe's %s command cannot run: %s is not an executable file", command, path)
		}
	}
	return nil
}

// activate makes r the version that its Package's commands run, and track the
// one in the Wanted List. If r is not on disk yet, tree is what fetch returned
// for it. Until the current link is switched, the earlier version's commands
// work as before, and links for commands that only r has lead nowhere.
func (s Store) activate(r Release, tree string, track wanted.Track) error {
	if err := os.MkdirAll(s.BinDir(), 0o755); err != nil {
		return err
	}
	for command := range r.Commands {
		if err := s.link(commandTarget(r.Name, command), filepath.Join(s.BinDir(), command)); err != nil {
			return err
		}
	}
	change, err := s.wantedList().Set(r.Name, track)
	if err != nil {
		return err
	}
	defer change.Discard()
	current := s.currentLink(r.Name)
	previous, err := os.Readlink(current)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	undo := func() error { return nil }
	if tree != "" {
		if undo, err = s.place(tree, r.PackageVersion); err != nil {
			return err
		}
	}
	if err := s.link(r.Version, current); err != nil {
		return errors.Join(err, undo())
	}
	if err := change.Commit(); err != nil {
		if previous == "" {
			return errors.Join(err, os.Remove(current), undo())
		}
		return errors.Join(err, s.link(previous, current), undo())
	}

	// The switch is done, so this is too late to fail.
	if err := s.removeDeadLinks(s.BinDir(), r.Name); err != nil {
		s.Warn(fmt.Sprintf("not all commands that %s no longer has are removed: %v", r.Name, err))
	}
	if err := s.linkShared(r.PackageVersion); err != nil {
		s.Warn(fmt.Sprintf("not all man pages and completions of %s are linked: %v", r.Name, err))
	}
	if previous != r.Version {
		if err := s.discardVersionsExcept(r.Name, r.Version, previous); err != nil {
			s.Warn(fmt.Sprintf("not all old versions of %s are deleted: %v", r.Name, err))
		}
	}
	return nil
}

// discardVersionsExcept deletes all but the given versions of a Package.
func (s Store) discardVersionsExcept(name string, keep ...string) error {
	dir := s.packageDir(name)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || slices.Contains(keep, entry.Name()) {
			continue
		}
		if err := s.discard(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// discard deletes a version directory. Moving it away first means that it is
// never half deleted where it was.
func (s Store) discard(versionDir string) error {
	discarded := filepath.Join(s.stagingDir(), "discarded")
	if err := os.Rename(versionDir, discarded); err != nil {
		return err
	}
	return os.RemoveAll(discarded)
}

// link makes path a symlink to target, replacing any earlier link in one step.
func (s Store) link(target, path string) error {
	staged := filepath.Join(s.stagingDir(), "link")
	if err := os.Symlink(target, staged); err != nil {
		return err
	}
	return os.Rename(staged, path)
}

// removeDeadLinks removes the links in dir, which is bin or share, to what the
// Package called name no longer provides.
func (s Store) removeDeadLinks(dir, name string) error {
	return walkFiles(dir, func(path string) error {
		if owner, ok := s.linkedPackage(path); !ok || owner != name || isProvided(path) {
			return nil
		}
		return os.Remove(path)
	})
}

// checkCommandsAreFree reports an error if another Package, or something that
// this Store did not install, occupies one of r's commands.
func (s Store) checkCommandsAreFree(r Release) error {
	for _, command := range slices.Sorted(maps.Keys(r.Commands)) {
		if err := s.checkIsFree(filepath.Join(s.BinDir(), command), "command "+command, r.Name); err != nil {
			return err
		}
	}
	return nil
}

// checkIsFree reports an error if the Package called name must not put a link
// at path, which holds what the text calls subject.
func (s Store) checkIsFree(path, subject, name string) error {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	owner, ok := s.linkedPackage(path)
	if !ok {
		return fmt.Errorf("%s exists but was not installed by punch; move it away first", path)
	}
	if owner != name && isProvided(path) {
		return fmt.Errorf("the %s already belongs to the Package %s", subject, owner)
	}
	return nil
}

// isProvided reports whether the active version of the Package that path links
// to still has what the link is for, even if damaged. The link alone proves
// nothing: it may be left from an install that did not finish or a Package
// whose files are gone.
func isProvided(path string) bool {
	target, err := os.Readlink(path)
	if err != nil {
		return false
	}
	_, err = os.Lstat(filepath.Join(filepath.Dir(path), target))
	return err == nil
}

// commandTarget is where the link in bin for a command leads. Like every
// target it is relative, so that the Store can be moved.
func commandTarget(name, command string) string {
	return filepath.Join("..", "packages", name, currentName, commandsDir, command)
}

// linkedPackage returns the name of the Package that the link at path, which is
// in bin or share, leads to.
func (s Store) linkedPackage(path string) (name string, ok bool) {
	target, err := os.Readlink(path)
	if err != nil || filepath.IsAbs(target) {
		return "", false
	}
	inPackages, ok := strings.CutPrefix(
		filepath.Join(filepath.Dir(path), target), s.packagesDir()+string(filepath.Separator))
	if !ok {
		return "", false
	}
	name, _, ok = strings.Cut(inPackages, string(filepath.Separator))
	return name, ok
}

// Active lists the active version of each Package, by name. A Package whose
// files are gone from disk does not count.
func (s Store) Active() ([]PackageVersion, error) {
	entries, err := os.ReadDir(s.packagesDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var active []PackageVersion
	for _, entry := range entries {
		link := s.currentLink(entry.Name())
		version, err := os.Readlink(link)
		if err != nil {
			continue // never fully installed
		}
		if _, err := os.Stat(link); err == nil {
			active = append(active, PackageVersion{Name: entry.Name(), Version: version})
		}
	}
	return active, nil
}
