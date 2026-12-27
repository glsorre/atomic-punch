package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/store"
	"github.com/glsorre/atomic-punch/internal/upstream"
	"github.com/glsorre/atomic-punch/internal/wanted"
)

// packageInfo is what is known of a Package without asking its Upstream.
type packageInfo struct {
	name        string
	description string
	upstream    string    // "" if unknown
	catalogue   string    // where its Recipe is, or "" if there is none
	recipe      candidate // to be used only if canAsk or canCheck is set
	commands    []string
	installed   installedPackage // its Version is "" if the Package is not installed
	from        string           // where the active version is from, if elsewhere than the Recipe now says
	isWanted    bool             // whether it is on the Wanted List, if it is not installed
	skipped     string           // the version that the user rolled back from, or ""
	canAsk      bool             // whether findNewest can tell the newest version
	canCheck    bool             // whether check can tell what upgrade would do
	notes       []string         // why something is missing
}

// newestFound is the newest version of a Package.
type newestFound struct {
	version  string             // what install would pick, or "" if that is not known
	releases []upstream.Release // all there are, if the Upstream was asked
	err      error              // why version is unknown or cannot be installed
}

// info shows what is known of the Package called name. It changes no Package.
func (a App) info(ctx context.Context, name string) error {
	if err := recipe.CheckName(name); err != nil {
		return err
	}
	available, err := a.openRecipes(ctx)
	if ctx.Err() != nil {
		return errors.New("interrupted")
	}
	i, err := a.gatherInfo(available, err, name)
	if err != nil {
		return err
	}
	var newest newestFound
	if i.canAsk {
		newest = a.findNewest(ctx, i.recipe)
	}
	checked := packageChecked{installed: i.installed, err: newest.err}
	if i.canCheck && newest.version != "" { // else check would fail for the same reason
		if newest.releases != nil { // so that check need not ask again
			available.fetched = map[string][]upstream.Release{name: newest.releases}
		}
		checked = a.check(ctx, available, i.installed)
	}
	if ctx.Err() != nil {
		return errors.New("interrupted")
	}
	facts, notes := i.report(&newest, &checked)
	for _, note := range notes {
		fmt.Fprintf(a.Stderr, "Note: %s\n", note)
	}
	if a.asJSON {
		return a.infoJSON(available, i, newest, checked, notes)
	}
	_, err = fmt.Fprintln(a.Stdout, strings.Join(facts, "\n"))
	return err
}

// gatherInfo finds out about the Package called name. It fails if that is neither
// installed nor in a Catalogue. If the Catalogues could not be opened, openErr says
// why, and only what is on disk counts.
func (a App) gatherInfo(available recipes, openErr error, name string) (packageInfo, error) {
	installed, err := a.installedPackages()
	if err != nil {
		return packageInfo{}, err
	}
	i := packageInfo{name: name, installed: installedPackage{PackageVersion: store.PackageVersion{Name: name}}}
	if at := slices.IndexFunc(installed, func(p installedPackage) bool { return p.Name == name }); at >= 0 {
		i.installed = installed[at]
	}
	isInstalled := i.installed.isInstalled()
	if openErr != nil {
		if !isInstalled {
			return packageInfo{}, openErr
		}
		i.notes = append(i.notes, openErr.Error())
		a.addInstalled(&i)
		return i, nil
	}
	r, lookUpErr := available.lookUp(name)
	if !isInstalled && !available.has(name) {
		return packageInfo{}, lookUpErr
	}
	i.description, i.recipe = available.description(name), r
	if available.has(name) {
		i.catalogue = "Shared Catalogue"
		switch {
		case available.dir != "":
			i.catalogue = available.dir
		case r.isOverride:
			i.catalogue = "Override in the Personal Catalogue"
		case r.isPersonal:
			i.catalogue = "Personal Catalogue"
		}
	}
	i.canAsk = lookUpErr == nil || len(r.history) > 0
	if lookUpErr == nil {
		i.upstream = r.Upstream()
		i.commands = slices.Sorted(maps.Keys(r.Commands))
		_, lookUpErr = available.find(name) // it may have no build
	}
	if lookUpErr != nil {
		i.notes = append(i.notes, cannotBringUpToDate(i.installed.PackageVersion, lookUpErr).Error())
	}
	if isInstalled {
		i.canCheck = lookUpErr == nil
		a.addInstalled(&i)
		return i, nil
	}
	if i.isWanted, err = a.store().IsWanted(name); err == nil && i.isWanted {
		i.installed.track, err = a.store().Track(name)
	}
	if err != nil {
		i.notes = append(i.notes, err.Error())
	}
	return i, nil
}

// addInstalled adds what is on disk of the Package, which is installed. What cannot be
// read becomes a note.
func (a App) addInstalled(i *packageInfo) {
	s, p := a.store(), i.installed.PackageVersion
	note := func(what string, err error) {
		i.notes = append(i.notes, fmt.Sprintf("cannot tell %s %s %s: %v", what, p.Name, p.Version, err))
	}
	origin, err := s.Origin(p)
	switch {
	case err != nil:
		note("where punch got", err)
	case i.upstream == "":
		i.upstream = origin
	case i.recipe.origin() == origin:
	case origin == "":
		i.from = "the Shared Catalogue"
	default:
		i.from = origin + " in your Personal Catalogue"
	}
	if i.commands, err = s.Commands(p); err != nil {
		note("the commands of", err)
	}
	if i.skipped, err = s.Skipped(p.Name); err != nil {
		note("which version upgrades skip after", err)
	}
	if i.skipped == p.Version {
		i.skipped = "" // punch was killed before a Rollback's switch
	}
	if _, err := s.Previous(p.Name); err != nil {
		i.notes = append(i.notes, err.Error())
	}
	if i.installed.track == "" {
		if _, err := s.Track(p.Name); err != nil {
			i.notes = append(i.notes, err.Error())
			i.canCheck = false // it would fail for the same reason
		}
	}
}

// findNewest finds the version of r that install would pick with no Track given. It
// asks the Upstream unless r is from the Shared Catalogue.
func (a App) findNewest(ctx context.Context, r candidate) newestFound {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	var found newestFound
	if !r.isShared {
		releases, err := a.client().Releases(ctx, r.Recipe)
		if err != nil {
			return newestFound{err: err}
		}
		found.releases = releases
		r.history, r.isFetched = releases, true
	}
	release, err := a.newest(ctx, r, wanted.Latest, "")
	if err != nil {
		found.err = err
		return found
	}
	found.version = release.Version
	if _, ok := r.Files[a.Platform]; ok { // else that is known already
		_, found.err = a.withFiles(ctx, r, release)
	}
	return found
}

// beingChecked is shown in place of a fact that is still being found out.
const beingChecked = "checking…"

// report has the lines to show the user: the facts, and notes on what is missing or
// needs explaining. Without newest or checked, which findNewest and check return, it
// says that they are still to come.
func (i packageInfo) report(newest *newestFound, checked *packageChecked) (facts, notes []string) {
	var rows [][]string
	add := func(label, fact string) {
		if fact != "" {
			rows = append(rows, []string{label + ":", fact})
		}
	}
	notes = slices.Clone(i.notes)
	isInstalled := i.installed.isInstalled()
	add("Description", i.description)
	add("Upstream", i.upstream)
	add("Recipe", i.catalogue)
	switch {
	case !i.canAsk:
	case newest == nil:
		add("Newest", beingChecked)
	case newest.version == "":
		add("Newest", "not known")
		notes = append(notes, newest.err.Error())
	default:
		add("Newest", newest.version)
		// What upgrade would do may tell of the same.
		isToldBelow := i.canCheck && (checked == nil || !checked.isOutdated() && checked.release.Version == newest.version)
		if newest.err != nil && !isToldBelow {
			notes = append(notes, newest.err.Error())
		}
	}
	add("Commands", strings.Join(i.commands, ", "))
	if isInstalled {
		version := i.installed.Version
		if i.from != "" {
			version += ", from " + i.from
		}
		add("Installed", version)
	} else if i.isWanted {
		add("Installed", "no, but it is on the Wanted List; punch sync would install it")
	}
	if i.installed.track != "" {
		add("Track", i.installed.track.String())
	}
	switch {
	case !i.canCheck:
	case checked == nil:
		add("Upgrade", beingChecked)
	case checked.isOutdated():
		upgrade := "to " + checked.release.Version
		if checked.hasMoved {
			upgrade += " from " + checked.recipe.catalogueName()
		}
		add("Upgrade", upgrade)
	case checked.err != nil && newest != nil && newest.version == "": // for the same reason
	case !checked.isNewest:
		notes = append(notes, checked.explanation())
	}
	if i.installed.previous != "" {
		add("Rollback", "to "+i.installed.previous)
	}
	if i.skipped != "" {
		add("Skipped", i.skipped+", since you rolled back from it")
	}
	return append([]string{i.name}, alignColumns(rows)...), notes
}
