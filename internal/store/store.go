// Package store manages the Packages on disk:
//
//	<root>/packages/<name>/<version>/  one directory per version
//	<root>/packages/<name>/current     link to the active version
//	<root>/bin/<command>               link to the active version's command
//	<root>/share/                      links to the active versions' man pages and
//	                                   completions (see share.go)
//	<root>/staging/                    work in progress, emptied by each install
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
)

// Store is a directory of installed Packages, normally ~/.punch. It is created
// on demand.
type Store struct {
	Root string
	// Warn tells the user about a problem that does not stop an Install, which
	// needs it set.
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

func (s Store) versionDir(p PackageVersion) string {
	return filepath.Join(s.packagesDir(), p.Name, p.Version)
}

const currentName = "current"

func (s Store) currentLink(name string) string {
	return filepath.Join(s.packagesDir(), name, currentName)
}

// Install makes r the active version of its Package. It calls download only if
// that version is not on disk intact, and rejects content that does not match
// r.SHA256. On failure the active version stays as it was.
func (s Store) Install(ctx context.Context, r Release, download func() (io.ReadCloser, error)) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.checkCommandsAreFree(r); err != nil {
		return err
	}
	// An install that was killed leaves its work behind.
	if err := os.RemoveAll(s.stagingDir()); err != nil {
		return err
	}
	if err := os.Mkdir(s.stagingDir(), 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(s.stagingDir())

	if !s.isIntact(r) {
		if err := s.add(ctx, r, download); err != nil {
			return err
		}
	}
	return s.activate(r)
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
		err = errors.New("another punch is installing something; try again when it is done")
	}
	if err != nil {
		return nil, errors.Join(err, dir.Close())
	}
	return dir.Close, nil
}

// add downloads r, unpacks it in the staging directory and moves it into place
// once it is verified and complete.
func (s Store) add(ctx context.Context, r Release, download func() (io.ReadCloser, error)) error {
	if err := os.MkdirAll(filepath.Dir(s.versionDir(r.PackageVersion)), 0o755); err != nil {
		return err
	}
	content, err := download()
	if err != nil {
		return err
	}
	defer content.Close()
	file := filepath.Join(s.stagingDir(), "download")
	gotSHA256, err := save(file, content)
	if err != nil {
		return err
	}
	if gotSHA256 != r.SHA256 {
		return fmt.Errorf("checksum mismatch: expected SHA-256 %s, downloaded file has %s", r.SHA256, gotSHA256)
	}

	unpacked := filepath.Join(s.stagingDir(), "unpacked")
	if err := os.Mkdir(unpacked, 0o755); err != nil {
		return err
	}
	tree, err := unpack(ctx, file, r.FileName, unpacked, r.Name)
	if err != nil {
		return err
	}
	if err := checkCommandsRun(tree, r.Commands); err != nil {
		return err
	}
	if err := s.writeMetadata(ctx, tree, r); err != nil {
		return err
	}

	// A damaged copy may be in the way. Renaming it means that it is never
	// half deleted while active.
	dir := s.versionDir(r.PackageVersion)
	damaged := filepath.Join(s.stagingDir(), "damaged")
	if err := os.Rename(dir, damaged); errors.Is(err, fs.ErrNotExist) {
		return os.Rename(tree, dir)
	} else if err != nil {
		return err
	}
	if err := os.Rename(tree, dir); err != nil {
		return errors.Join(err, os.Rename(damaged, dir))
	}
	return nil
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

// activate makes r the version that its Package's commands run. Until the
// current link is switched, the earlier version's commands work as before, and
// links for commands that only r has lead nowhere.
func (s Store) activate(r Release) error {
	if err := os.MkdirAll(s.BinDir(), 0o755); err != nil {
		return err
	}
	for command := range r.Commands {
		if err := s.link(commandTarget(r.Name, command), filepath.Join(s.BinDir(), command)); err != nil {
			return err
		}
	}
	if err := s.link(r.Version, s.currentLink(r.Name)); err != nil {
		return err
	}
	if err := s.unlinkDroppedCommands(r); err != nil {
		return err
	}
	// The switch is done, so this is too late to fail.
	if err := s.linkShared(r.PackageVersion); err != nil {
		s.Warn(fmt.Sprintf("not all man pages and completions of %s are linked: %v", r.Name, err))
	}
	return nil
}

// link makes path a symlink to target, replacing any earlier link in one step.
func (s Store) link(target, path string) error {
	staged := filepath.Join(s.stagingDir(), "link")
	if err := os.Symlink(target, staged); err != nil {
		return err
	}
	return os.Rename(staged, path)
}

// unlinkDroppedCommands removes the links of commands that an earlier version
// of r's Package provided and r does not.
func (s Store) unlinkDroppedCommands(r Release) error {
	entries, err := os.ReadDir(s.BinDir())
	if err != nil {
		return err
	}
	for _, entry := range entries {
		command := entry.Name()
		owner, ok := s.linkedPackage(filepath.Join(s.BinDir(), command))
		if _, provided := r.Commands[command]; !ok || owner != r.Name || provided {
			continue
		}
		if err := os.Remove(filepath.Join(s.BinDir(), command)); err != nil {
			return err
		}
	}
	return nil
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
