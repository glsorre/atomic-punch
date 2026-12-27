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
	"slices"
	"strings"
	"time"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

const (
	// catalogueFile is the file for clients, a Shared.
	catalogueFile = "catalogue.json"
	// checksumsFile is the job's own memory, a ledger.
	checksumsFile = "checksums.json"
	// descriptionsFile is in the directory of Recipes, and maps the names of
	// Packages to their descriptions.
	descriptionsFile = "descriptions.json"
)

// packageTimeout limits the time for one Package, so that an Upstream that
// stalls does not keep the others from being updated.
const packageTimeout = 5 * time.Minute

// Publish brings the files in the directory published up to date with the
// Recipes in the directory recipes and the releases of their Upstreams.
//
// A Package that fails keeps its last published state, Recipe included, so that
// the two still match. The others are updated and the files are written, but
// Publish returns an error that names every failure.
//
// Descriptions do not depend on the Upstreams, so they are updated regardless. A
// Package without one is published too. If descriptionsFile cannot be read, that is
// also a failure, and the last published descriptions stay.
//
// A checksum that differs from the recorded one is such a failure, and stays
// one until someone finds out why it changed. To accept the new checksum,
// remove the old one from checksumsFile.
func Publish(ctx context.Context, client upstream.Client, recipes, published string) error {
	paths, err := filepath.Glob(filepath.Join(recipes, "*.toml"))
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("found no Recipes in %s", recipes)
	}
	last, checksums, err := readPublished(published)
	if err != nil {
		return err
	}
	next := Shared{Format: Format, Packages: map[string]Package{}}
	var failures []error
	descriptions, err := readDescriptions(recipes)
	if err != nil {
		failures = append(failures, err)
	}
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".toml")
		p, known := last.Packages[name]
		description := p.Description
		if descriptions != nil {
			description = descriptions[name]
		}
		if updated, err := resolve(ctx, client, path, name, checksums); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
		} else {
			p, known = updated, true
		}
		if known {
			p.Description = description
			next.Packages[name] = p
		}
	}
	return errors.Join(append(failures,
		write(filepath.Join(published, checksumsFile), checksums),
		write(filepath.Join(published, catalogueFile), next),
	)...)
}

// readDescriptions returns the descriptions in the directory of Recipes, by Package
// name. They are nil only if there is an error.
func readDescriptions(recipes string) (map[string]string, error) {
	descriptions := map[string]string{}
	text, err := os.ReadFile(filepath.Join(recipes, descriptionsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return descriptions, nil
	}
	if err == nil {
		err = json.Unmarshal(text, &descriptions)
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", descriptionsFile, err)
	}
	return descriptions, nil
}

// readPublished reads what the last run wrote. There is nothing before the
// first run.
func readPublished(dir string) (Shared, ledger, error) {
	checksums := ledger{}
	text, err := os.ReadFile(filepath.Join(dir, catalogueFile))
	if errors.Is(err, fs.ErrNotExist) {
		return Shared{}, checksums, nil
	}
	if err != nil {
		return Shared{}, nil, err
	}
	last, err := Parse(text)
	if err != nil {
		return Shared{}, nil, err
	}
	text, err = os.ReadFile(filepath.Join(dir, checksumsFile))
	if err != nil {
		return Shared{}, nil, err
	}
	if err := json.Unmarshal(text, &checksums); err != nil {
		return Shared{}, nil, fmt.Errorf("reading the recorded checksums: %w", err)
	}
	return last, checksums, nil
}

// write replaces file in one step, so that it is never published half-written.
func write(file string, content any) error {
	text, err := json.MarshalIndent(content, "", "  ")
	if err != nil {
		return err
	}
	partial := file + ".partial"
	if err := os.WriteFile(partial, append(text, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(partial, file)
}

// resolve reads the Recipe in path, for the Package called name, and asks the
// Upstream for its releases.
func resolve(ctx context.Context, client upstream.Client, path, name string, checksums ledger) (Package, error) {
	ctx, cancel := context.WithTimeout(ctx, packageTimeout)
	defer cancel()
	if err := recipe.CheckName(name); err != nil {
		return Package{}, err
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return Package{}, err
	}
	r, err := recipe.Parse(name, string(text), recipe.NoRelease)
	if err != nil {
		return Package{}, fmt.Errorf("invalid Recipe: %w", err)
	}
	releases, err := client.Releases(ctx, r)
	if err != nil {
		return Package{}, err
	}
	releases = history(r, releases)
	if len(releases) == 0 {
		return Package{}, fmt.Errorf("%s has no releases that match the Recipe", r.Upstream())
	}
	for i := range releases {
		release, err := client.WithChecksums(ctx, r, releases[i])
		if err != nil {
			return Package{}, err
		}
		releases[i] = release
		for platform, file := range release.Files {
			file.SHA256, err = checksums.verify(ctx, name+"/"+release.Version+"/"+file.Name, file)
			if err != nil {
				return Package{}, err
			}
			release.Files[platform] = file
		}
		for path, file := range release.Extra {
			file.SHA256, err = checksums.verify(ctx, name+"/"+release.Version+"/"+file.Name, file)
			if err != nil {
				return Package{}, err
			}
			release.Extra[path] = file
		}
	}
	return Package{Recipe: string(text), Releases: releases}, nil
}

// ledger holds every file whose checksum was ever published or computed, by
// "<Package>/<version>/<file name>". It outlives the releases themselves, so
// that a file cannot change by being away for a while.
type ledger map[string]upstream.File

// verify returns the checksum of file, computing it if the Upstream publishes
// no SHA-256 and none is recorded under key. It fails if a different one is, or if
// the file does not match the SHA-512 that the Upstream publishes instead.
func (l ledger) verify(ctx context.Context, key string, file upstream.File) (string, error) {
	recorded, known := l[key]
	if file.SHA256 == "" && known && recorded.URL == file.URL {
		if file.SHA512 != recorded.SHA512 {
			return "", fmt.Errorf("the SHA-512 checksum of %s changed from %s to %s", key, recorded.SHA512, file.SHA512)
		}
		return recorded.SHA256, nil
	}
	if file.SHA256 == "" {
		var err error
		if file.SHA256, err = checksum(ctx, file); err != nil {
			return "", err
		}
	}
	if known && file.SHA256 != recorded.SHA256 {
		return "", fmt.Errorf("the checksum of %s changed from %s to %s", key, recorded.SHA256, file.SHA256)
	}
	l[key] = file
	return file.SHA256, nil
}

// newestKept is how many of a Package's newest releases are published. Of each
// major line older than those, only the newest release is. See history for .NET and
// Python.
const newestKept = 20

// history selects the releases of r's Package to publish. They must be newest
// first. For .NET, only the newest one of each supported major line is, since the
// job must download every file, of about 225 MB, to compute its checksum. For Python,
// the older lines of which the newest release is kept are minor ones, such as 3.12.
func history(r recipe.Recipe, releases []upstream.Release) []upstream.Release {
	newest := newestKept
	if r.Site == recipe.DotnetSite {
		newest = 0
		releases = slices.DeleteFunc(releases, func(release upstream.Release) bool { return release.EndOfLife })
	}
	lineOf := upstream.Major
	if r.Site == recipe.PythonSite {
		lineOf = upstream.Minor
	}
	var kept []upstream.Release
	lastLine := ""
	for i, release := range releases {
		line := lineOf(release.Version)
		if i < newest || line != lastLine {
			kept = append(kept, release)
		}
		lastLine = line
	}
	return kept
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
