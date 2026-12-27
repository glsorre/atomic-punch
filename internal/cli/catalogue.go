package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/upstream"
	"github.com/glsorre/atomic-punch/internal/wanted"
)

// recipes is where a command finds the Recipes of Packages.
type recipes struct {
	dir      string           // a Catalogue directory to use instead of all others, or ""
	shared   catalogue.Shared // empty if dir is set
	personal catalogue.Personal
	// personalState says how far personal can be relied on.
	personalState personalState
	// isOffline is whether a Catalogue was due to be refreshed but could not be.
	isOffline bool
	platform  recipe.Platform
	punch     string // the version of the running punch
}

type personalState int

const (
	personalNone     personalState = iota // the user has no Personal Catalogue
	personalUnusable                      // they have one, but it cannot be read
	personalReady
)

// candidate is a Package that can be installed.
type candidate struct {
	recipe.Recipe
	isShared   bool // whether it is from the Shared Catalogue
	isPersonal bool // whether it is from the Personal Catalogue
	isOverride bool // whether it also takes precedence over a shared Recipe
	// history has the releases that the Shared Catalogue knows, newest first.
	history []upstream.Release
}

// origin is the store.Release's Origin for any version of r.
func (r candidate) origin() string {
	if !r.isPersonal {
		return ""
	}
	return r.Upstream()
}

// catalogueName is what to call the Catalogue that r is from in messages.
func (r candidate) catalogueName() string {
	if r.isPersonal {
		return "your Personal Catalogue"
	}
	return "the Shared Catalogue"
}

// source is the store.Release's Source for a version of r.
func (r candidate) source(version string) string {
	if r.Site != "" {
		return r.Upstream() + "/" + version
	}
	return r.Upstream() + "/" + strings.ReplaceAll(r.GitHub.Tag, recipe.VersionPlaceholder, version)
}

// openRecipes gets the Recipes ready for use, refreshing the local copies of the
// Catalogues if that is due. A command calls it once, so that it asks for each at
// most once however many Packages it handles.
func (a App) openRecipes(ctx context.Context) (recipes, error) {
	if a.loadRecipes != nil {
		return a.loadRecipes(ctx)
	}
	available := recipes{dir: a.Catalogue, platform: a.Platform, punch: a.Version}
	if available.dir != "" {
		return available, nil
	}
	var err error
	available.shared, err = catalogue.Local{
		Path:    filepath.Join(a.Home, "shared-catalogue.json"),
		URL:     a.SharedCatalogueURL,
		Now:     a.Now,
		Warn:    a.warn,
		Offline: func() { available.isOffline = true },
	}.Load(ctx, a.refresh)
	if err != nil {
		return available, err
	}
	return available, a.addPersonal(ctx, &available)
}

// addPersonal adds the Personal Catalogue, if the user has one. If it cannot be
// used, that is reported but the Shared Catalogue still works.
func (a App) addPersonal(ctx context.Context, available *recipes) error {
	location, err := a.store().PersonalCatalogue()
	if err == nil && location == "" {
		return nil
	}
	setting := wanted.PersonalCatalogueSetting + " in " + a.store().WantedPath()
	if err == nil {
		available.personal, err = catalogue.PersonalSource{
			Location: location,
			Setting:  setting,
			UserHome: a.UserHome,
			Punch:    a.Version,
			CopyPath: filepath.Join(a.Home, "personal-catalogue.json"),
			Now:      a.Now,
			Warn:     a.warn,
			Offline:  func() { available.isOffline = true },

			WithoutTerminal: a.isView,
		}.Load(ctx, a.refresh)
	}
	if ctx.Err() != nil {
		return err
	}
	if err != nil {
		available.personalState = personalUnusable
		a.warn(fmt.Sprintf("cannot use your Personal Catalogue, so its Recipes and Overrides are left out. It is set by %s: %v",
			setting, err))
		return nil
	}
	available.personalState = personalReady
	for _, file := range slices.Sorted(maps.Keys(available.personal.Invalid)) {
		a.warn(fmt.Sprintf("invalid Recipe %s in your Personal Catalogue: %v", file, available.personal.Invalid[file]))
	}
	return nil
}

// find returns the Package called name, which must have a build for this
// platform.
func (available recipes) find(name string) (candidate, error) {
	var found candidate
	var err error
	personal, isPersonal := available.personal.Recipes[name]
	tooNew, isTooNew := available.personal.TooNew[name]
	_, inShared := available.shared.Packages[name]
	switch {
	case available.dir != "":
		found.Recipe, err = recipe.Load(available.dir, name, available.punch)
	case isPersonal:
		found.Recipe, found.isPersonal, found.isOverride = personal, true, inShared
	case isTooNew:
		err = tooNew
	case available.personal.IsInvalid(name):
		err = fmt.Errorf("the Recipe for %s in your Personal Catalogue is invalid", name)
	case !inShared && recipe.CheckName(name) == nil && available.personalState == personalReady:
		err = fmt.Errorf("no Recipe for %q in the Shared Catalogue or your Personal Catalogue", name)
	case !inShared && recipe.CheckName(name) == nil && available.personalState == personalUnusable:
		err = fmt.Errorf("no Recipe for %q in the Shared Catalogue, and your Personal Catalogue cannot be used", name)
	default:
		found.isShared = true
		found.history = available.shared.Packages[name].Releases
		found.Recipe, err = available.shared.Recipe(name, available.punch)
	}
	if err != nil {
		return candidate{}, err
	}
	if _, ok := found.Files[available.platform]; !ok {
		return candidate{}, fmt.Errorf("%s has no build for %s", name, available.platform)
	}
	return found, nil
}

// noteOverride tells the user if r is an Override.
func (a App) noteOverride(r candidate) {
	if r.isOverride {
		fmt.Fprintf(a.Stderr, "Note: using the Override of %s in your Personal Catalogue, not the Shared Catalogue's Recipe\n", r.Name)
	}
}

// search lists the Packages whose name contains text, with the newest version
// if the Shared Catalogue tells.
func (a App) search(ctx context.Context, text string) error {
	available, err := a.openRecipes(ctx)
	if err != nil {
		return err
	}
	names, err := available.search(text)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return noMatch(text)
	}
	table := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for _, name := range names {
		if available.dir != "" {
			fmt.Fprintln(table, name)
			continue
		}
		fmt.Fprintf(table, "%s\t%s\n", name, available.describe(name))
	}
	return table.Flush()
}

func noMatch(text string) error { return fmt.Errorf("no Package matches %q", text) }

// search returns the names of the Packages whose name contains text.
func (available recipes) search(text string) ([]string, error) {
	names := slices.AppendSeq(available.personal.Names(), maps.Keys(available.shared.Packages))
	slices.Sort(names)
	names = slices.Compact(names)
	if available.dir != "" {
		var err error
		if names, err = recipe.Names(available.dir); err != nil {
			return nil, err
		}
	}
	return slices.DeleteFunc(names, func(name string) bool {
		return !strings.Contains(name, strings.ToLower(text))
	}), nil
}

// describe tells what install would pick for a Package: the newest version in
// the Shared Catalogue, or the Personal Catalogue's Recipe. For the latter, the
// version is unknown without asking the Upstream. If the Recipe needs a newer punch,
// it tells that instead.
func (available recipes) describe(name string) string {
	shared, inShared := available.shared.Packages[name]
	if _, ok := available.personal.Recipes[name]; ok {
		if inShared {
			return "Override in the Personal Catalogue"
		}
		return "in the Personal Catalogue"
	}
	if available.personal.IsInvalid(name) {
		return "invalid Recipe in the Personal Catalogue"
	}
	if tooNew, ok := available.personal.TooNew[name]; ok {
		return describeTooNew(tooNew)
	}
	_, err := available.shared.Recipe(name, available.punch)
	if tooNew, ok := errors.AsType[recipe.NeedsPunch](err); ok {
		return describeTooNew(tooNew)
	}
	newest, ok := newestOf(shared.Releases, wanted.Latest, "")
	if !ok {
		return ""
	}
	if _, ok := newest.Files[available.platform]; !ok {
		return fmt.Sprintf("%s has no build for %s", newest.Version, available.platform)
	}
	return newest.Version
}

func describeTooNew(e recipe.NeedsPunch) string {
	return fmt.Sprintf("needs punch %s or later", e.Minimum)
}
