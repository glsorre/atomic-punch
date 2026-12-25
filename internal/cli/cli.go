// Package cli implements the punch command.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/store"
	"github.com/glsorre/atomic-punch/internal/upstream"
	"github.com/glsorre/atomic-punch/internal/wanted"
)

// CatalogueVariable is the environment variable naming the Catalogue
// directory to use. It is a developer setting until Catalogues can be registered.
const CatalogueVariable = "PUNCH_CATALOGUE"

const usage = `Usage:
  punch install <name>[@version]   Install a Package and add it to the Wanted List
  punch remove <name>              Remove a Package, also from the Wanted List
  punch upgrade [name]             Upgrade one or all Packages within their Tracks
  punch rollback <name>            Return to the previously installed version
  punch sync [--prune]             Install and upgrade what the Wanted List asks for;
                                   --prune removes Packages that are not on it
  punch list                       List installed Packages

The version sets the Package's Track. With none, it follows the newest release;
@22 stays within 22.x, @22.3 within 22.3.x, and @22.3.0 never moves.

` + CatalogueVariable + ` must name a Catalogue directory of TOML Recipes.
`

// shellSetup explains how to have man pages and completions found. Its
// argument is the Store's share directory.
const shellSetup = `Man pages and shell completions are linked in %[1]s.
  man:  finds them through your PATH; only if you set MANPATH, add %[1]s/man to it
  bash: install bash-completion 2 and add this to ~/.bashrc:
          export XDG_DATA_DIRS="%[1]s:${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
  zsh:  add this to ~/.zshrc, before any other use of compinit:
          fpath=("%[1]s/zsh/site-functions" $fpath)
          autoload -Uz compinit && compinit
  fish: add this to ~/.config/fish/config.fish:
          set -a fish_complete_path "%[1]s/fish/vendor_completions.d"
`

// App is the punch command and its surroundings.
type App struct {
	Home       string // where Packages are installed, normally ~/.punch
	Catalogue  string // directory of Recipes
	GitHubURL  string // base URL of the GitHub API
	Platform   recipe.Platform
	SearchPath string // the user's PATH
	Stdout     io.Writer
	Stderr     io.Writer
}

// Run executes one command line, without the program name, and returns the
// exit code.
func (a App) Run(ctx context.Context, args []string) int {
	var command string
	if len(args) > 0 {
		command = args[0]
	}
	var err error
	switch {
	case command == "install" && len(args) == 2:
		err = a.install(ctx, args[1])
	case command == "remove" && len(args) == 2:
		err = a.remove(args[1])
	case command == "upgrade" && len(args) == 1:
		err = a.upgradeAll(ctx)
	case command == "upgrade" && len(args) == 2:
		err = a.upgrade(ctx, args[1])
	case command == "rollback" && len(args) == 2:
		err = a.rollback(args[1])
	case command == "sync" && len(args) == 1:
		err = a.sync(ctx, false)
	case command == "sync" && len(args) == 2 && args[1] == "--prune":
		err = a.sync(ctx, true)
	case command == "list" && len(args) == 1:
		err = a.list()
	case command == "help" || command == "--help" || command == "-h":
		fmt.Fprint(a.Stdout, usage+"\n")
		fmt.Fprintf(a.Stdout, shellSetup, a.store().ShareDir())
	default:
		fmt.Fprint(a.Stderr, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintf(a.Stderr, "punch: %v\n", err)
		return 1
	}
	return 0
}

// store is where Packages are installed.
func (a App) store() store.Store {
	return store.Store{Root: a.Home, Warn: func(message string) {
		fmt.Fprintf(a.Stderr, "Warning: %s\n", message)
	}}
}

// install takes a Package's name, which "@" and a Track may follow.
func (a App) install(ctx context.Context, argument string) error {
	name, trackText, hasTrack := strings.Cut(argument, "@")
	track := wanted.Latest
	if hasTrack {
		var err error
		if track, err = wanted.ParseTrack(trackText); err != nil {
			return err
		}
	}
	r, err := a.loadRecipe(name)
	if err != nil {
		return err
	}
	release, err := a.newest(ctx, r, track, "")
	if err != nil {
		return err
	}
	version := release.Version
	file, err := a.fileFor(r, release)
	if err != nil {
		return err
	}
	s := a.store()
	hadShare := exists(s.ShareDir())
	err = s.Install(ctx, storeRelease(r, version, file), track, a.downloader(ctx, file))
	if err != nil {
		return fmt.Errorf("installing %s %s: %w", r.Name, version, err)
	}
	fmt.Fprintf(a.Stdout, "Installed %s %s\n", r.Name, version)
	a.explainPath()
	a.explainNewShare(hadShare)
	return nil
}

// explainPath explains how to have commands found, unless they are already.
func (a App) explainPath() {
	binDir := a.store().BinDir()
	onPath := slices.ContainsFunc(filepath.SplitList(a.SearchPath), func(dir string) bool {
		return filepath.Clean(dir) == binDir
	})
	if !onPath {
		fmt.Fprintf(a.Stderr, "%[1]s is not on your PATH. Add this to your shell's startup file:\n  export PATH=\"%[1]s:$PATH\"\n", binDir)
	}
}

// explainNewShare explains the share directory if a change has just created it.
// Once is enough: help repeats it.
func (a App) explainNewShare(hadShare bool) {
	if dir := a.store().ShareDir(); !hadShare && exists(dir) {
		fmt.Fprintf(a.Stderr, shellSetup, dir)
	}
}

// loadRecipe returns the Recipe of the Package called name, which must have a
// build for this platform.
func (a App) loadRecipe(name string) (recipe.Recipe, error) {
	if a.Catalogue == "" {
		return recipe.Recipe{}, fmt.Errorf("no Catalogue: set %s to a directory of Recipes", CatalogueVariable)
	}
	r, err := recipe.Load(a.Catalogue, name)
	if err != nil {
		return recipe.Recipe{}, err
	}
	if _, ok := r.Files[a.Platform]; !ok {
		return recipe.Recipe{}, fmt.Errorf("%s has no build for %s", r.Name, a.Platform)
	}
	return r, nil
}

// storeRelease is what the Store must know to install file as a version of r.
func storeRelease(r recipe.Recipe, version string, file upstream.File) store.Release {
	return store.Release{
		PackageVersion:      store.PackageVersion{Name: r.Name, Version: version},
		FileName:            file.Name,
		SHA256:              file.SHA256,
		Commands:            r.Commands,
		Man:                 r.Man,
		Completions:         r.Completions,
		GenerateCompletions: r.GenerateCompletions,
	}
}

func (a App) downloader(ctx context.Context, file upstream.File) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) {
		fmt.Fprintf(a.Stderr, "Downloading %s\n", file.URL)
		return download(ctx, file.URL)
	}
}

// upgradeAll upgrades every installed Package.
func (a App) upgradeAll(ctx context.Context) error {
	active, err := a.store().Active()
	if err != nil {
		return err
	}
	return a.forEach(ctx, "upgrade", active, func(p store.PackageVersion) error {
		return a.bringUpToDate(ctx, p)
	})
}

// sync makes the installed Packages satisfy the Wanted List. It reports those
// that are not on the list, or removes them if prune is set. It removes none if
// one on the list cannot be installed for a reason that is known beforehand: a
// mistyped name must not cost the user a Package that works.
func (a App) sync(ctx context.Context, prune bool) error {
	s := a.store()
	active, err := s.Active()
	if err != nil {
		return err
	}
	names, err := s.Wanted()
	if err != nil {
		return err
	}
	// Removals go first: they may free commands that wanted Packages need.
	var packages []store.PackageVersion
	var pruneErr error
	if prune {
		pruneErr = a.checkWanted(names)
	}
	unpruned := false
	versions := map[string]string{}
	for _, p := range active {
		versions[p.Name] = p.Version
		if slices.Contains(names, p.Name) {
			continue
		}
		switch {
		case prune && pruneErr == nil:
			packages = append(packages, p)
		case prune:
			unpruned = true
		default:
			fmt.Fprintf(a.Stdout, "%s %s is not on the Wanted List; punch sync --prune would remove it\n", p.Name, p.Version)
		}
	}
	for _, name := range names {
		packages = append(packages, store.PackageVersion{Name: name, Version: versions[name]})
	}
	hadBin := exists(s.BinDir())
	err = a.forEach(ctx, "sync", packages, func(p store.PackageVersion) error {
		if slices.Contains(names, p.Name) {
			return a.bringUpToDate(ctx, p)
		}
		if err := s.Prune(p.Name); err != nil {
			return fmt.Errorf("cannot remove %s: %w", p.Name, err)
		}
		fmt.Fprintf(a.Stdout, "Removed %s\n", p.Name)
		return nil
	})
	if !hadBin && exists(s.BinDir()) {
		a.explainPath()
	}
	if unpruned {
		err = errors.Join(err, fmt.Errorf("no Package was removed, since not all on the Wanted List can be installed: %w", pruneErr))
	}
	return err
}

// checkWanted reports the first of the names on the Wanted List that is invalid
// or has no usable Track or Recipe. It does not ask any Upstream.
func (a App) checkWanted(names []string) error {
	for _, name := range names {
		if err := recipe.CheckName(name); err != nil {
			return err
		}
		if _, err := a.store().Track(name); err != nil {
			return err
		}
		if _, err := a.loadRecipe(name); err != nil {
			return err
		}
	}
	return nil
}

// forEach calls change for each of the packages on behalf of a command. One that
// fails does not stop the others.
func (a App) forEach(ctx context.Context, command string, packages []store.PackageVersion, change func(store.PackageVersion) error) error {
	failed := 0
	for _, p := range packages {
		if ctx.Err() != nil {
			return fmt.Errorf("interrupted; run punch %s again for the remaining Packages", command)
		}
		if err := change(p); err != nil {
			fmt.Fprintf(a.Stderr, "punch: %v\n", err)
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%s failed for %d of %d Packages", command, failed, len(packages))
	}
	return nil
}

// upgrade upgrades the Package called name.
func (a App) upgrade(ctx context.Context, name string) error {
	if err := recipe.CheckName(name); err != nil {
		return err
	}
	active, err := a.store().Active()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(active, func(p store.PackageVersion) bool { return p.Name == name })
	if i < 0 {
		return fmt.Errorf("%s is not installed", name)
	}
	return a.bringUpToDate(ctx, active[i])
}

// bringUpToDate replaces active, the active version of its Package, by the newest
// one within the Track. If active.Version is "", the Package is not installed
// yet. After a Rollback, it does not return to the version rolled back from, and
// leaves a version within the Track only for one that is newer than that.
func (a App) bringUpToDate(ctx context.Context, active store.PackageVersion) error {
	s := a.store()
	installed, verb := true, "upgrade"
	if active.Version == "" {
		installed, verb = false, "install"
	}
	upToDate := func() error {
		fmt.Fprintf(a.Stdout, "%s %s is up to date\n", active.Name, active.Version)
		return nil
	}
	fail := func(err error) error { return fmt.Errorf("cannot %s %s: %w", verb, active.Name, err) }
	if err := recipe.CheckName(active.Name); err != nil {
		return fail(err) // the user may have edited the Wanted List
	}
	if err := s.FinishSwitch(active.Name); err != nil {
		return fail(err)
	}
	track, err := s.Track(active.Name)
	if err != nil {
		return fail(err)
	}
	satisfied := installed && track.Includes(active.Version)
	if track.IsExact() && satisfied {
		return upToDate()
	}
	skipped, err := s.Skipped(active.Name)
	if err != nil {
		return fail(err)
	}
	// The user may have turned to a Track without the skipped version since.
	skips := skipped != "" && track.Includes(skipped)
	staysRolledBack := func() error {
		if !installed { // its files were deleted since
			return fail(fmt.Errorf("you rolled back from %s, and there is nothing newer; use punch install to choose a version", skipped))
		}
		fmt.Fprintf(a.Stdout, "%s stays at %s: you rolled back from %s, and there is nothing newer\n", active.Name, active.Version, skipped)
		return nil
	}
	if track.IsExact() && skips {
		return staysRolledBack()
	}
	r, err := a.loadRecipe(active.Name)
	if err != nil {
		return fail(err)
	}
	// A version within the Track is worth keeping until there is one newer than
	// the skipped one. Otherwise any other within the Track is better.
	avoid := ""
	if skips && !satisfied {
		avoid = skipped
	}
	release, err := a.newest(ctx, r, track, avoid)
	if err != nil {
		return fail(err)
	}
	version := release.Version
	// The active version is newer if its Upstream has withdrawn it. It is
	// outside the Track if the user has edited the Wanted List.
	if satisfied && upstream.CompareVersions(version, active.Version) <= 0 {
		return upToDate()
	}
	if skips && (version == skipped || satisfied && upstream.CompareVersions(version, skipped) < 0) {
		return staysRolledBack()
	}
	file, err := a.fileFor(r, release)
	if err != nil {
		return fail(err)
	}
	hadShare := exists(s.ShareDir())
	if err := s.Upgrade(ctx, active.Version, storeRelease(r, version, file), track, a.downloader(ctx, file)); err != nil {
		return fail(fmt.Errorf("installing %s: %w", version, err))
	}
	if installed {
		fmt.Fprintf(a.Stdout, "Upgraded %s from %s to %s\n", active.Name, active.Version, version)
	} else {
		fmt.Fprintf(a.Stdout, "Installed %s %s\n", active.Name, version)
	}
	a.explainNewShare(hadShare)
	return nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// newest finds the newest release of a Package within track. It returns the
// version to avoid, if any, only if there is no other.
// It asks the Upstream directly; ADR 0002 has the Shared Catalogue replace that
// for all but Personal Catalogues and old versions.
func (a App) newest(ctx context.Context, r recipe.Recipe, track wanted.Track, avoid string) (upstream.Release, error) {
	fail := func(err error) (upstream.Release, error) { return upstream.Release{}, err }
	releases, err := upstream.Client{GitHubURL: a.GitHubURL}.Releases(ctx, r)
	if err != nil {
		return fail(err)
	}
	if len(releases) == 0 {
		return fail(fmt.Errorf("%s has no installable release", r.Name))
	}
	i := slices.IndexFunc(releases, func(release upstream.Release) bool {
		return track.Includes(release.Version) && release.Version != avoid
	})
	if i < 0 && avoid != "" {
		i = slices.IndexFunc(releases, func(release upstream.Release) bool { return release.Version == avoid })
	}
	if i < 0 {
		return fail(fmt.Errorf("%s has no installable release %s; its newest is %s", r.Name, track, releases[0].Version))
	}
	return releases[i], nil
}

// fileFor returns the file of a release of r for this platform, which must have
// a checksum.
func (a App) fileFor(r recipe.Recipe, release upstream.Release) (upstream.File, error) {
	file, ok := release.Files[a.Platform]
	if !ok {
		return upstream.File{}, fmt.Errorf("%s %s has no build for %s", r.Name, release.Version, a.Platform)
	}
	if file.SHA256 == "" {
		return upstream.File{}, fmt.Errorf("cannot verify %s %s: its Upstream publishes no SHA-256 checksum", r.Name, release.Version)
	}
	return file, nil
}

func download(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Join(fmt.Errorf("downloading %s: %s", url, resp.Status), resp.Body.Close())
	}
	return resp.Body, nil
}

func (a App) remove(name string) error {
	if err := a.store().Remove(name); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Removed %s\n", name)
	return nil
}

func (a App) rollback(name string) error {
	from, to, err := a.store().Rollback(name)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Rolled back %s from %s to %s\n", name, from, to)
	return nil
}

func (a App) list() error {
	active, err := a.store().Active()
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for _, p := range active {
		fmt.Fprintf(table, "%s\t%s\n", p.Name, p.Version)
	}
	return table.Flush()
}
