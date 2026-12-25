package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/wanted"
)

// Rollback makes the previous version of the Package called name active again,
// without a download or its Recipe. The version it leaves is deleted and becomes
// the skipped one. The Wanted List stays as it is. On failure everything does.
func (s Store) Rollback(name string) (from, to string, err error) {
	if err := recipe.CheckName(name); err != nil {
		return "", "", err
	}
	done, err := s.begin()
	if err != nil {
		return "", "", err
	}
	defer done()
	s.finishSwitch(name)
	from, err = os.Readlink(s.currentLink(name))
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", fmt.Errorf("%s is not installed", name)
	}
	if err != nil {
		return "", "", err
	}
	skippedBefore, err := s.Skipped(name)
	if err != nil {
		return "", "", err
	}
	to, err = s.previous(name, from, skippedBefore)
	if err != nil {
		return "", "", err
	}
	fail := func(err error) (string, string, error) {
		return "", "", fmt.Errorf("cannot roll back %s to %s: %w", name, to, err)
	}
	r, err := s.releaseOnDisk(PackageVersion{Name: name, Version: to})
	if err != nil {
		return fail(err)
	}
	if err := s.checkCommandsAreFree(r); err != nil {
		return fail(err)
	}

	// Before the switch, so that no kill can lose it. finishSwitch drops it if
	// the switch did not happen.
	if err := s.link(from, s.skippedLink(name)); err != nil {
		return fail(err)
	}
	unchangedList := func() (*wanted.Change, error) { return &wanted.Change{}, nil }
	if err := s.activate(r, "", unchangedList); err != nil {
		restore := os.Remove(s.skippedLink(name))
		if skippedBefore != "" {
			restore = s.link(skippedBefore, s.skippedLink(name))
		}
		return fail(errors.Join(err, restore, s.removeDeadLinks(s.BinDir(), name)))
	}
	return from, to, nil
}

// previous returns the one version on disk of the Package called name that is
// neither active nor skipped. The skipped one is there only if deleting it failed.
func (s Store) previous(name, active, skipped string) (string, error) {
	entries, err := os.ReadDir(s.packageDir(name))
	if err != nil {
		return "", err
	}
	var previous string
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == active || entry.Name() == skipped {
			continue
		}
		if previous != "" {
			// Deleting old versions has failed, which was a warning then.
			return "", fmt.Errorf("cannot tell which version of %s was the previous one: both %s and %s are in %s",
				name, previous, entry.Name(), s.packageDir(name))
		}
		previous = entry.Name()
	}
	if previous == "" {
		return "", fmt.Errorf("%s has no previous version to roll back to", name)
	}
	return previous, nil
}

// releaseOnDisk returns what activate must know of a version that is on disk. It
// fails if one of the version's commands cannot run.
func (s Store) releaseOnDisk(p PackageVersion) (Release, error) {
	r := Release{PackageVersion: p, Commands: map[string]string{}}
	links, err := os.ReadDir(filepath.Join(s.versionDir(p), commandsDir))
	if err != nil {
		return Release{}, err
	}
	for _, link := range links {
		path := filepath.Join(commandsDir, link.Name())
		info, err := os.Stat(filepath.Join(s.versionDir(p), path))
		if err != nil || !isExecutable(info) {
			return Release{}, fmt.Errorf("its files are damaged: the %s command cannot run", link.Name())
		}
		r.Commands[link.Name()] = path
	}
	return r, nil
}

// Skipped returns the version that the user last rolled back from, or "" if
// there is none or it was installed again since. Upgrades must not return to it.
func (s Store) Skipped(name string) (string, error) {
	version, err := os.Readlink(s.skippedLink(name))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return version, err
}

func (s Store) skippedLink(name string) string {
	return filepath.Join(s.packageDir(name), "skipped")
}
