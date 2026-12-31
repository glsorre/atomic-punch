// Package cli implements the punch command.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/store"
	"github.com/glsorre/atomic-punch/internal/upstream"
	"github.com/glsorre/atomic-punch/internal/wanted"
)

// CatalogueVariable is the environment variable naming a Catalogue directory to
// use instead of the Shared and Personal Catalogues. It is a developer setting,
// for trying out Recipes.
const CatalogueVariable = "PUNCH_CATALOGUE"

const usage = `Usage:
  punch                            Browse and change Packages in a full-screen view
  punch install <name>[@version]   Install a Package and add it to the Wanted List
  punch remove <name>              Remove a Package, also from the Wanted List
  punch upgrade [name]             Upgrade one or all Packages within their Tracks
  punch outdated                   List what upgrade would change, without changing it
  punch rollback <name>            Return to the previously installed version
  punch sync [--prune]             Install and upgrade what the Wanted List asks for;
                                   --prune removes Packages that are not on it
  punch list                       List installed Packages
  punch search <word>...           List available Packages whose names or descriptions
                                   match every word
  punch info <name>                Show what is known of a Package, installed or not
  punch completions <shell>        Print the completions of punch itself for bash, zsh
                                   or fish
  punch --version                  Show the version of punch itself

The version sets the Package's Track. With none, it follows the newest release,
which for Node is the newest LTS one;
@22 stays within 22.x, @22.3 within 22.3.x, and @22.3.0 never moves.

Packages come from the Shared Catalogue. install, upgrade, outdated,
sync, search and info refresh the local copy of it if that is over an hour old, or
with --refresh.

With --json, list, search, info and outdated print JSON for use in scripts.

You can add a Personal Catalogue: a directory or git repository with a file
<name>.toml for each Package. Its Recipes take precedence over the shared ones.
Put its path or git URL in ~/.punch/punch.toml:
  [catalogues]
  personal = "~/recipes"
A git repository is refreshed like the Shared Catalogue; a directory is read as it is.

To try out Recipes, set ` + CatalogueVariable + ` to a directory of them, which is
then used instead of both.
`

// shellSetup explains how to have man pages and completions found. Its
// argument is the Store's share directory.
const shellSetup = `Man pages and shell completions are linked in %[1]s.
  man:  finds them through your PATH; only if you set MANPATH, add %[1]s/man to it
  bash: with bash 4.2 or later, install bash-completion 2 and add this to ~/.bashrc:
          export XDG_DATA_DIRS="%[1]s:${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
  zsh:  add this to ~/.zshrc, before any other use of compinit:
          fpath=("%[1]s/zsh/site-functions" $fpath)
          autoload -Uz compinit && compinit
  fish: add this to ~/.config/fish/config.fish:
          set -a fish_complete_path "%[1]s/fish/vendor_completions.d"
`

// pruneFlag is accepted by sync.
const pruneFlag = "--prune"

// refreshFlag is accepted by refreshingCommands, which use a Catalogue.
const refreshFlag = "--refresh"

var refreshingCommands = []string{"install", "upgrade", "outdated", "sync", "search", "info"}

// App is the punch command and its surroundings.
type App struct {
	Version     string // of punch itself
	Home        string // where Packages are installed, normally ~/.punch
	UserHome    string // the home directory, for which "~" stands in punch.toml
	Catalogue   string // directory of Recipes to use instead of all Catalogues, if not empty
	GitHubURL   string // base URL of the GitHub API
	NodeURL     string // base URL of Node's releases
	GoURL       string // base URL of Go's releases
	AdoptiumURL string // base URL of Adoptium's API, for Java
	DotnetURL   string // base URL of the metadata on .NET's releases
	ZigURL      string // base URL of Zig's releases
	RustURL     string // base URL of Rust's releases
	PythonURL   string // base URL of the index of Python's builds
	Platform    recipe.Platform
	SearchPath  string    // the user's PATH
	Stdin       io.Reader // used only by the full-screen view
	Stdout      io.Writer
	Stderr      io.Writer

	GitHubToken        string // raises GitHub's rate limit; empty for users
	SharedCatalogueURL string // where the Shared Catalogue is published
	Now                func() time.Time
	Rename             func(from, to string) error // replaces os.Rename for Packages, if not nil

	refresh catalogue.Refresh // when to refresh the Catalogues
	asJSON  bool              // whether to print results as JSON
	// isView is whether this works for the full-screen view, which has the terminal
	// to itself. onWarning then gets the warnings instead of Stderr.
	isView    bool
	onWarning func(message string)
	// These are optional: loadRecipes replaces what openRecipes does, and
	// onDownload is told how a download gets on.
	loadRecipes func(context.Context) (recipes, error)
	onDownload  func(downloadProgress)
}

// Run executes one command line, without the program name, and returns the
// exit code.
func (a App) Run(ctx context.Context, args []string) int {
	var command string
	if len(args) > 0 {
		command = args[0]
	}
	if command == completeCommand { // its arguments are not flags of its own
		a.complete(ctx, args[1:])
		return 0
	}
	if i := slices.Index(args, refreshFlag); i > 0 && slices.Contains(refreshingCommands, command) {
		a.refresh = catalogue.RefreshAlways
		args = slices.Delete(slices.Clone(args), i, i+1)
	}
	if slices.Contains(args, jsonFlag) {
		if !slices.Contains(jsonCommands, command) {
			fmt.Fprint(a.Stderr, usage)
			return 2
		}
		a.asJSON = true
		args = slices.DeleteFunc(slices.Clone(args), func(arg string) bool { return arg == jsonFlag })
	}
	var err error
	switch {
	case len(args) == 0 && a.hasTerminal():
		err = a.browse(ctx)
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
	case command == "sync" && len(args) == 2 && args[1] == pruneFlag:
		err = a.sync(ctx, true)
	case command == "search" && len(args) >= 2:
		err = a.search(ctx, strings.Join(args[1:], " "))
	case command == "info" && len(args) == 2:
		err = a.info(ctx, args[1])
	case command == "outdated" && len(args) == 1:
		err = a.outdated(ctx)
	case command == "list" && len(args) == 1:
		err = a.list()
	case command == "completions" && len(args) == 2:
		err = a.printCompletions(args[1])
	case command == "--version" && len(args) == 1:
		fmt.Fprintf(a.Stdout, "punch %s\n", a.Version)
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
	return store.Store{Root: a.Home, Warn: a.warn, WithoutTerminal: a.isView, Rename: a.Rename}
}

func (a App) warn(message string) {
	if a.isView {
		a.onWarning(message)
		return
	}
	fmt.Fprintf(a.Stderr, "Warning: %s\n", message)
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
	available, err := a.openRecipes(ctx)
	if err != nil {
		return err
	}
	r, err := available.find(name)
	if _, ok := errors.AsType[recipe.NeedsPunch](err); ok {
		return cannotBringUpToDate(store.PackageVersion{Name: name}, err)
	}
	if err != nil {
		return err
	}
	a.noteOverride(r)
	release, err := a.newestAnywhere(ctx, r, track)
	if err != nil {
		return err
	}
	version := release.Version
	release, err = a.withFiles(ctx, r, release)
	if err != nil {
		return err
	}
	s := a.store()
	active, err := s.Active()
	if err != nil {
		return err
	}
	hadShare := exists(s.ShareDir())
	err = s.Install(ctx, storeRelease(r, release, a.Platform), track, a.downloader(ctx, release))
	if err != nil {
		return fmt.Errorf("installing %s %s: %w", r.Name, version, err)
	}
	fmt.Fprintf(a.Stdout, "Installed %s %s\n", r.Name, version)
	if i := indexOf(active, r.Name); i >= 0 {
		a.noteNativeGlobals(r.Name, active[i].Version, version)
	}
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

// storeRelease is what the Store must know to install a release of r, which must
// have a file for platform.
func storeRelease(r candidate, release upstream.Release, platform recipe.Platform) store.Release {
	file := release.Files[platform]
	var extra []store.ExtraFile
	for _, path := range slices.Sorted(maps.Keys(release.Extra)) {
		extra = append(extra, store.ExtraFile{Path: path, FileName: release.Extra[path].Name, SHA256: release.Extra[path].SHA256})
	}
	return store.Release{
		PackageVersion:      store.PackageVersion{Name: r.Name, Version: release.Version},
		FileName:            file.Name,
		SHA256:              file.SHA256,
		IsVerified:          file.SHA512 != "",
		Source:              r.source(release.Version),
		Origin:              r.origin(),
		Root:                r.Roots[platform],
		Merge:               r.Merge,
		Extra:               extra,
		Commands:            r.CommandsOn(platform),
		Man:                 slices.Concat(r.Man, r.PlatformMan[platform]),
		Completions:         r.Completions,
		GenerateCompletions: r.GenerateCompletions,
		CompletionShells:    r.CompletionShells,
		GenerateMan:         r.GenerateMan,
		NPM:                 r.NPM,
	}
}

// downloader returns a function that downloads a file of a release: the one for this
// platform or an extra one.
func (a App) downloader(ctx context.Context, release upstream.Release) func(fileName string) (io.ReadCloser, error) {
	return func(fileName string) (io.ReadCloser, error) {
		files := append(slices.Collect(maps.Values(release.Extra)), release.Files[a.Platform])
		i := slices.IndexFunc(files, func(file upstream.File) bool { return file.Name == fileName })
		if i < 0 {
			return nil, fmt.Errorf("the release has no file %s", fileName)
		}
		file := files[i]
		fmt.Fprintf(a.Stderr, "Downloading %s\n", file.URL)
		content, err := upstream.Download(ctx, file)
		if err != nil || a.onDownload == nil {
			return content, err
		}
		return &watchedDownload{Content: content, report: a.onDownload}, nil
	}
}

// upgradeAll upgrades every installed Package.
func (a App) upgradeAll(ctx context.Context) error {
	active, err := a.store().Active()
	if err != nil {
		return err
	}
	available, err := a.openRecipes(ctx)
	if err != nil {
		return err
	}
	return a.forEach(ctx, "upgrade", active, func(p store.PackageVersion) error {
		return a.bringUpToDate(ctx, available, p)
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
	available, err := a.openRecipes(ctx)
	if err != nil {
		return err
	}
	// Removals go first: they may free commands that wanted Packages need.
	var packages []store.PackageVersion
	var pruneErr error
	if prune {
		pruneErr = a.checkWanted(available, names)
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
			return a.bringUpToDate(ctx, available, p)
		}
		if err := a.removeWith(s.Prune, p.Name); err != nil {
			return fmt.Errorf("cannot remove %s: %w", p.Name, err)
		}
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
func (a App) checkWanted(available recipes, names []string) error {
	for _, name := range names {
		if err := recipe.CheckName(name); err != nil {
			return err
		}
		if _, err := a.store().Track(name); err != nil {
			return err
		}
		_, err := available.find(name)
		if _, ok := errors.AsType[recipe.NeedsPunch](err); ok {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err != nil {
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

// indexOf returns the index of the Package called name, or -1.
func indexOf(packages []store.PackageVersion, name string) int {
	return slices.IndexFunc(packages, func(p store.PackageVersion) bool { return p.Name == name })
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
	i := indexOf(active, name)
	if i < 0 {
		return fmt.Errorf("%s is not installed", name)
	}
	available, err := a.openRecipes(ctx)
	if err != nil {
		return err
	}
	return a.bringUpToDate(ctx, available, active[i])
}

// bringUpToDate replaces active, the active version of its Package, by the one
// that decide picks, if any. If active.Version is "", the Package is not
// installed yet.
func (a App) bringUpToDate(ctx context.Context, available recipes, active store.PackageVersion) error {
	s := a.store()
	if err := recipe.CheckName(active.Name); err != nil {
		return cannotBringUpToDate(active, err) // the user may have edited the Wanted List
	}
	if err := s.FinishSwitch(active.Name); err != nil {
		return cannotBringUpToDate(active, err)
	}
	d, err := a.decide(ctx, available, active)
	a.noteOverride(d.recipe)
	if err != nil {
		return err
	}
	if d.stays != "" {
		fmt.Fprintln(a.Stdout, d.stays)
		return nil
	}
	r, version := d.recipe, d.release.Version
	release, err := a.withFiles(ctx, r, d.release)
	if err != nil {
		return cannotBringUpToDate(active, err)
	}
	hadShare := exists(s.ShareDir())
	if err := s.Upgrade(ctx, active.Version, storeRelease(r, release, a.Platform), d.track, a.downloader(ctx, release)); err != nil {
		return cannotBringUpToDate(active, fmt.Errorf("installing %s: %w", version, err))
	}
	installed := active.Version != ""
	if d.hasMoved {
		fmt.Fprintf(a.Stdout, "Replaced %s %s by %s from %s\n", active.Name, active.Version, version, r.catalogueName())
	} else if installed {
		fmt.Fprintf(a.Stdout, "Upgraded %s from %s to %s\n", active.Name, active.Version, version)
	} else {
		fmt.Fprintf(a.Stdout, "Installed %s %s\n", active.Name, version)
	}
	if installed {
		a.noteNativeGlobals(active.Name, active.Version, version)
	}
	a.explainNewShare(hadShare)
	return nil
}

// cannotBringUpToDate says that err keeps active from being brought up to date.
func cannotBringUpToDate(active store.PackageVersion, err error) error {
	verb := "upgrade"
	if active.Version == "" {
		verb = "install"
	}
	return fmt.Errorf("cannot %s %s: %w", verb, active.Name, err)
}

// decision is what is to be done to bring a Package up to date.
type decision struct {
	stays    string           // tells the user why the active version stays, or "" if release replaces it
	isNewest bool             // whether it stays just because there is nothing newer
	release  upstream.Release // what to install, if stays is ""
	track    wanted.Track
	hasMoved bool // whether the active version is from elsewhere than the Recipe now says
	// recipe is the one used, or the zero candidate if none was needed. It is set
	// even if decide then fails.
	recipe candidate
}

// decide picks what is to replace active, the active version of its Package: the
// newest one within the Track. It changes nothing. If active.Version is "", the
// Package is not installed yet. After a Rollback, it does not return to the
// version rolled back from, and leaves a version within the Track only for one
// that is newer than that.
//
// Otherwise, a version from elsewhere than the Recipe now says is replaced even by
// an older one: the user has added or removed an Override since. So is one from a
// line newer than the newest LTS release if the Track now follows LTS releases.
func (a App) decide(ctx context.Context, available recipes, active store.PackageVersion) (d decision, err error) {
	s := a.store()
	installed := active.Version != ""
	stay := func(format string, args ...any) (decision, error) {
		d.stays = active.Name + " " + fmt.Sprintf(format, args...)
		return d, nil
	}
	upToDate := func() (decision, error) {
		d.isNewest = true
		return stay("%s is up to date", active.Version)
	}
	fail := func(err error) (decision, error) { return d, cannotBringUpToDate(active, err) }
	d.track, err = s.Track(active.Name)
	if err != nil {
		return fail(err)
	}
	track := d.track
	origin := ""
	if installed {
		if origin, err = s.Origin(active); err != nil {
			return fail(err)
		}
	}
	r, findErr := available.find(active.Name)
	d.hasMoved = installed && findErr == nil && r.origin() != origin
	satisfied := installed && track.Includes(active.Version)
	if track.IsExact() && satisfied && !d.hasMoved {
		return upToDate()
	}
	skipped, err := s.Skipped(active.Name)
	if err != nil {
		return fail(err)
	}
	if installed && skipped == active.Version {
		skipped = "" // punch was killed before a Rollback's switch
	}
	// The user may have turned to a Track without the skipped version since.
	skips := skipped != "" && track.Includes(skipped)
	staysRolledBack := func() (decision, error) {
		if !installed { // its files were deleted since
			return fail(fmt.Errorf("you rolled back from %s, and there is nothing newer; use punch install to choose a version", skipped))
		}
		return stay("stays at %s: you rolled back from %s, and there is nothing newer", active.Version, skipped)
	}
	if track.IsExact() && skips {
		return staysRolledBack()
	}
	if origin != "" && available.personalState == personalUnusable {
		return fail(errors.New("it was installed from your Personal Catalogue, which cannot be used"))
	}
	if findErr != nil {
		return fail(findErr)
	}
	d.recipe = r
	if d.hasMoved && !skips {
		satisfied = false
	}
	// A version within the Track is worth keeping until there is one newer than
	// the skipped one. Otherwise any other within the Track is better.
	avoid := ""
	if skips && !satisfied {
		avoid = skipped
	}
	if satisfied || skips {
		d.release, err = a.newest(ctx, r, track, avoid)
	} else {
		d.release, err = a.newestAnywhere(ctx, r, track)
	}
	if errors.Is(err, errNotInHistory) { // so there is nothing newer to be had
		if skips {
			return staysRolledBack()
		}
		return stay("stays at %s: the Shared Catalogue no longer has a release %s", active.Version, track)
	}
	if err != nil {
		return fail(err)
	}
	version := d.release.Version
	if track == wanted.Latest && isBeyondLTS(active.Version, d.release) {
		satisfied = false // the user has turned from that line to the newest LTS
	}
	if d.hasMoved && satisfied {
		if upstream.CompareVersions(version, skipped) <= 0 {
			return staysRolledBack()
		}
		satisfied = false
	}
	// The active version is newer if its Upstream has withdrawn it. It is
	// outside the Track if the user has edited the Wanted List.
	if satisfied && upstream.CompareVersions(version, active.Version) <= 0 {
		return upToDate()
	}
	if skips && (version == skipped || satisfied && upstream.CompareVersions(version, skipped) < 0) {
		return staysRolledBack()
	}
	return d, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// newest finds the newest release of a Package within track, as newestOf does. It returns the
// version to avoid, if any, only if there is no other.
//
// It does not ask the Upstream about a Package from the Shared Catalogue (see
// ADR 0002), but returns errNotInHistory if the published history has nothing
// within track.
func (a App) newest(ctx context.Context, r candidate, track wanted.Track, avoid string) (upstream.Release, error) {
	fail := func(err error) (upstream.Release, error) { return upstream.Release{}, err }
	releases := r.history
	if !r.isShared && !r.isFetched {
		var err error
		if releases, err = a.client().Releases(ctx, r.Recipe); err != nil {
			return fail(err)
		}
	}
	if len(releases) == 0 {
		return fail(fmt.Errorf("%s has no installable release", r.Name))
	}
	release, ok := newestOf(releases, track, avoid)
	switch {
	case ok:
		return release, nil
	case r.isShared:
		return fail(errNotInHistory)
	default:
		return fail(fmt.Errorf("%s has no installable release %s; its newest is %s", r.Name, track, releases[0].Version))
	}
}

// newestOf picks from releases, which are newest first. If the Upstream has LTS
// releases, the newest one of those is what wanted.Latest stands for.
func newestOf(releases []upstream.Release, track wanted.Track, avoid string) (release upstream.Release, ok bool) {
	onlyLTS := track == wanted.Latest && slices.ContainsFunc(releases, func(release upstream.Release) bool { return release.LTS })
	i := slices.IndexFunc(releases, func(release upstream.Release) bool {
		return track.Includes(release.Version) && release.Version != avoid && (release.LTS || !onlyLTS)
	})
	if i < 0 && avoid != "" {
		i = slices.IndexFunc(releases, func(release upstream.Release) bool { return release.Version == avoid })
	}
	if i < 0 {
		return upstream.Release{}, false
	}
	return releases[i], true
}

// isBeyondLTS reports whether active is from a newer major line than newest, the
// newest LTS release. No release of such a line is an LTS one yet.
func isBeyondLTS(active string, newest upstream.Release) bool {
	return newest.LTS && upstream.CompareVersions(upstream.Major(active), upstream.Major(newest.Version)) > 0
}

// errNotInHistory says that the Shared Catalogue has no version within a Track.
// The Upstream may have one.
var errNotInHistory = errors.New("the Shared Catalogue has no version within the Track")

// newestAnywhere is like newest, but asks the Upstream for what the published
// history does not have.
func (a App) newestAnywhere(ctx context.Context, r candidate, track wanted.Track) (upstream.Release, error) {
	release, err := a.newest(ctx, r, track, "")
	if !errors.Is(err, errNotInHistory) {
		return release, err
	}
	if track.IsExact() {
		release, ok, err := a.client().Release(ctx, r.Recipe, string(track))
		if err == nil && !ok {
			err = fmt.Errorf("%s has no installable release %s; its newest is %s", r.Name, track, r.history[0].Version)
		}
		return release, err
	}
	r.isShared, r.isFetched = false, false
	return a.newest(ctx, r, track, "")
}

func (a App) client() upstream.Client {
	return upstream.Client{GitHubURL: a.GitHubURL, GitHubToken: a.GitHubToken, NodeURL: a.NodeURL, GoURL: a.GoURL, AdoptiumURL: a.AdoptiumURL, DotnetURL: a.DotnetURL, ZigURL: a.ZigURL, RustURL: a.RustURL, PythonURL: a.PythonURL}
}

// hasBuild reports whether a release has a file for this platform.
func (a App) hasBuild(release upstream.Release) bool {
	_, ok := release.Files[a.Platform]
	return ok
}

// withFiles returns a release of r with every checksum that is published. It fails
// if the release has no file for this platform.
func (a App) withFiles(ctx context.Context, r candidate, release upstream.Release) (upstream.Release, error) {
	if a.hasBuild(release) {
		var err error
		if release, err = a.client().WithChecksums(ctx, r.Recipe, release); err != nil {
			return upstream.Release{}, err
		}
	}
	if !a.hasBuild(release) { // Rust's manifest may just have shown so
		return upstream.Release{}, noBuild{r.Name, release.Version, a.Platform}
	}
	return release, nil
}

// noBuild says that a release has no file for this platform.
type noBuild struct {
	name, version string
	platform      recipe.Platform
}

func (e noBuild) Error() string {
	return fmt.Sprintf("%s %s has no build for %s", e.name, e.version, e.platform)
}

func (a App) remove(name string) error { return a.removeWith(a.store().Remove, name) }

// removeWith removes a Package with one of the Store's ways to do so, and tells
// the user what of npm's remains.
func (a App) removeWith(remove func(name string) error, name string) error {
	hadNPM := recipe.CheckName(name) == nil && a.store().HasNPM(name)
	if err := remove(name); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Removed %s\n", name)
	if hadNPM {
		if globals, dir := a.npmGlobals(); len(globals) > 0 {
			fmt.Fprintf(a.Stderr, "Note: what you installed with npm install -g remains in %s, and needs Node to run: %s\n",
				dir, strings.Join(globals, ", "))
		}
	}
	return nil
}

// npmGlobals is store.NPMGlobals for a note to the user, which can do without.
func (a App) npmGlobals() (names []string, dir string) {
	names, dir, err := a.store().NPMGlobals()
	if err != nil {
		a.warn(fmt.Sprintf("cannot tell what is installed with npm install -g: %v", err))
	}
	return names, dir
}

// noteNativeGlobals tells the user what may no longer work after the Package
// called name, if it is the one with npm, went from one major version to another.
func (a App) noteNativeGlobals(name, from, to string) {
	if upstream.Major(from) == upstream.Major(to) || !a.store().HasNPM(name) {
		return
	}
	if globals, _ := a.npmGlobals(); len(globals) > 0 {
		fmt.Fprintf(a.Stderr, "Note: programs with native code may need reinstalling for %s %s with npm install -g. You have: %s\n",
			name, upstream.Major(to), strings.Join(globals, ", "))
	}
}

func (a App) rollback(name string) error {
	from, to, err := a.store().Rollback(name)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Rolled back %s from %s to %s\n", name, from, to)
	a.noteNativeGlobals(name, from, to)
	return nil
}

func (a App) list() error {
	active, err := a.store().Active()
	if err != nil {
		return err
	}
	if a.asJSON {
		return a.listJSON(active)
	}
	table := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for _, p := range active {
		fmt.Fprintf(table, "%s\t%s\n", p.Name, p.Version)
	}
	return table.Flush()
}
