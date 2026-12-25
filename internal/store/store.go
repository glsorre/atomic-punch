// Package store manages the Packages on disk:
//
//	<root>/packages/<name>/<version>/  one directory per version
//	<root>/bin/<command>               links to the active versions' commands
//
// A version directory only ever appears complete and verified. The links are
// the only record of which version is active.
package store

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Store is a directory of installed Packages, normally ~/.punch. It is created
// on demand.
type Store struct {
	Root string
}

// PackageVersion is one version of a Package.
type PackageVersion struct {
	Name    string
	Version string
}

// BinDir is the directory that belongs on the user's PATH.
func (s Store) BinDir() string { return filepath.Join(s.Root, "bin") }

func (s Store) packagesDir() string { return filepath.Join(s.Root, "packages") }

func (s Store) versionDir(p PackageVersion) string {
	return filepath.Join(s.packagesDir(), p.Name, p.Version)
}

// Install makes p, a bare executable, the active version of its Package. It
// calls download only if that version is not on disk intact, and rejects content
// that does not match sha256. On failure the active version stays as it was.
func (s Store) Install(p PackageVersion, sha256 string, download func() (io.ReadCloser, error)) error {
	if err := s.checkCommandIsOurs(p.Name); err != nil {
		return err
	}
	if onDisk, err := fileSHA256(filepath.Join(s.versionDir(p), p.Name)); err != nil || onDisk != sha256 {
		if err := s.add(p, sha256, download); err != nil {
			return err
		}
	}
	return s.activate(p)
}

// add downloads p into a temporary directory and moves it into place once it
// is verified.
func (s Store) add(p PackageVersion, wantSHA256 string, download func() (io.ReadCloser, error)) error {
	parent := filepath.Dir(s.versionDir(p))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(parent, ".incoming-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging) // does nothing once the directory is renamed
	if err := os.Chmod(staging, 0o755); err != nil {
		return err
	}

	content, err := download()
	if err != nil {
		return err
	}
	defer content.Close()
	gotSHA256, err := writeExecutable(filepath.Join(staging, p.Name), content)
	if err != nil {
		return err
	}
	if gotSHA256 != wantSHA256 {
		return fmt.Errorf("checksum mismatch: expected SHA-256 %s, downloaded file has %s", wantSHA256, gotSHA256)
	}
	// A damaged copy may be in the way.
	if err := os.RemoveAll(s.versionDir(p)); err != nil {
		return err
	}
	return os.Rename(staging, s.versionDir(p))
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// writeExecutable writes content to path and returns its SHA-256.
func writeExecutable(path string, content io.Reader) (string, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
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

// activate points p's command at p, replacing any earlier link in one step.
func (s Store) activate(p PackageVersion) error {
	if err := os.MkdirAll(s.BinDir(), 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(s.Root, ".link-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	link := filepath.Join(staging, p.Name)
	if err := os.Symlink(linkTarget(p), link); err != nil {
		return err
	}
	return os.Rename(link, filepath.Join(s.BinDir(), p.Name))
}

// checkCommandIsOurs reports an error if something other than a link made by
// this Store occupies command.
func (s Store) checkCommandIsOurs(command string) error {
	path := filepath.Join(s.BinDir(), command)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, ok := s.linkedPackage(command); !ok {
		return fmt.Errorf("%s exists but was not installed by punch; move it away first", path)
	}
	return nil
}

// linksToPackages starts the target of every link this Store makes. Targets are
// relative, so that the Store can be moved.
const linksToPackages = "../packages/"

func linkTarget(p PackageVersion) string {
	return linksToPackages + filepath.Join(p.Name, p.Version, p.Name)
}

// linkedPackage returns the Package version that a command links to.
func (s Store) linkedPackage(command string) (p PackageVersion, ok bool) {
	target, err := os.Readlink(filepath.Join(s.BinDir(), command))
	if err != nil {
		return PackageVersion{}, false
	}
	inPackages, ok := strings.CutPrefix(target, linksToPackages)
	parts := strings.Split(inPackages, "/")
	if !ok || len(parts) < 3 {
		return PackageVersion{}, false
	}
	return PackageVersion{Name: parts[0], Version: parts[1]}, true
}

// Active lists the active version of each Package, by name. A link whose Package
// is gone from disk does not count.
func (s Store) Active() ([]PackageVersion, error) {
	entries, err := os.ReadDir(s.BinDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var active []PackageVersion
	for _, entry := range entries {
		p, ok := s.linkedPackage(entry.Name())
		if !ok {
			continue
		}
		if _, err := os.Stat(filepath.Join(s.BinDir(), entry.Name())); err == nil {
			active = append(active, p)
		}
	}
	return active, nil
}
