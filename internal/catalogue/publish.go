package catalogue

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

// Publish brings file, the Shared Catalogue, up to date with the Recipes in dir
// and the releases of their Upstreams.
//
// A Package that fails keeps its last published state, Recipe included, so that
// the two still match. The others are updated and file is written, but Publish
// returns an error that names every failure.
//
// A checksum that differs from the published one is such a failure, and stays
// one until someone finds out why it changed. To accept the new checksum,
// remove the version from file.
func Publish(ctx context.Context, client upstream.Client, dir, file string) error {
	recipes, err := filepath.Glob(filepath.Join(dir, "*.toml"))
	if err != nil {
		return err
	}
	if len(recipes) == 0 {
		return fmt.Errorf("found no Recipes in %s", dir)
	}
	last, err := read(file)
	if err != nil {
		return err
	}
	next := Shared{Format: Format, Packages: map[string]Package{}}
	var failures []error
	for _, path := range recipes {
		name := strings.TrimSuffix(filepath.Base(path), ".toml")
		p, known := last.Packages[name]
		if updated, err := resolve(ctx, client, dir, name, p); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
		} else {
			p, known = updated, true
		}
		if known {
			next.Packages[name] = p
		}
	}
	return errors.Join(append(failures, write(file, next))...)
}

// write replaces file in one step, so that it is never published half-written.
func write(file string, shared Shared) error {
	text, err := json.MarshalIndent(shared, "", "  ")
	if err != nil {
		return err
	}
	partial := file + ".partial"
	if err := os.WriteFile(partial, append(text, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(partial, file)
}

// read reads the last published file. There is none before the first run.
func read(file string) (Shared, error) {
	text, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return Shared{}, nil
	}
	if err != nil {
		return Shared{}, err
	}
	return Parse(text)
}

// resolve asks the Upstream of the Package called name for its releases. Its
// last published state supplies the checksums that the Upstream does not.
func resolve(ctx context.Context, client upstream.Client, dir, name string, last Package) (Package, error) {
	r, err := recipe.Load(dir, name)
	if err != nil {
		return Package{}, err
	}
	text, err := os.ReadFile(filepath.Join(dir, name+".toml"))
	if err != nil {
		return Package{}, err
	}
	releases, err := client.Releases(ctx, r)
	if err != nil {
		return Package{}, err
	}
	if len(releases) == 0 {
		return Package{}, fmt.Errorf("%s has no releases that match the Recipe", r.GitHub.Repo)
	}
	releases = history(releases)
	for _, release := range releases {
		for platform, file := range release.Files {
			recorded, known := recordedFile(last, release.Version, file.Name)
			if file.SHA256 == "" && recorded.URL == file.URL {
				file.SHA256 = recorded.SHA256
			}
			if file.SHA256 == "" {
				if file.SHA256, err = checksum(ctx, file); err != nil {
					return Package{}, err
				}
			}
			if known && file.SHA256 != recorded.SHA256 {
				return Package{}, fmt.Errorf("the checksum of %s %s changed from %s to %s", release.Version, file.Name, recorded.SHA256, file.SHA256)
			}
			release.Files[platform] = file
		}
	}
	return Package{Recipe: string(text), Releases: releases}, nil
}

// newestKept is how many of a Package's newest releases are published. Of each
// major line older than those, only the newest release is.
const newestKept = 20

// history selects the releases to publish. They must be newest first.
func history(releases []upstream.Release) []upstream.Release {
	var kept []upstream.Release
	lastMajor := ""
	for i, release := range releases {
		major, _, _ := strings.Cut(release.Version, ".")
		if i < newestKept || major != lastMajor {
			kept = append(kept, release)
		}
		lastMajor = major
	}
	return kept
}

// recordedFile finds a version's file in the last published state.
func recordedFile(last Package, version, name string) (file upstream.File, ok bool) {
	for _, release := range last.Releases {
		if release.Version != version {
			continue
		}
		for _, file := range release.Files {
			if file.Name == name {
				return file, true
			}
		}
	}
	return upstream.File{}, false
}

// checksum downloads file to compute its SHA-256.
func checksum(ctx context.Context, file upstream.File) (string, error) {
	body, err := upstream.Download(ctx, file)
	if err != nil {
		return "", err
	}
	defer body.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, body); err != nil {
		return "", fmt.Errorf("downloading %s: %w", file.URL, err)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}
