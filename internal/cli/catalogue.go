package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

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
	// fetched has all releases of Packages that the Upstream was already asked for,
	// by name. It is only for those that are not from the Shared Catalogue.
	fetched map[string][]upstream.Release
}

type personalState int

const (
	personalNone     personalState = iota // the user has no Personal Catalogue
	personalUnusable                      // they have one, but it cannot be read
	personalReady
)

// candidate is a Package that a Catalogue has a Recipe for. One that find returns can
// be installed.
type candidate struct {
	recipe.Recipe
	isShared   bool // whether it is from the Shared Catalogue
	isPersonal bool // whether it is from the Personal Catalogue
	isOverride bool // whether it also takes precedence over a shared Recipe
	// history has the releases that the Shared Catalogue knows, newest first. If
	// isFetched is set, it has all those of the Upstream instead.
	history   []upstream.Release
	isFetched bool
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

// has reports whether a Catalogue has a Recipe for the Package called name, even one
// that this punch cannot use.
func (available recipes) has(name string) bool {
	if available.dir != "" {
		names, err := recipe.Names(available.dir)
		return err == nil && slices.Contains(names, name)
	}
	_, inShared := available.shared.Packages[name]
	return inShared || slices.Contains(available.personal.Names(), name)
}

// find returns the Package called name, which must have a build for this
// platform.
func (available recipes) find(name string) (candidate, error) {
	found, err := available.lookUp(name)
	if err != nil {
		return candidate{}, err
	}
	if _, ok := found.Files[available.platform]; !ok {
		return candidate{}, fmt.Errorf("%s has no build for %s", name, available.platform)
	}
	return found, nil
}

// mayInstall reports whether there is a version of the Package called name to install,
// as far as is known without asking its Upstream.
func (available recipes) mayInstall(name string) bool {
	r, err := available.find(name)
	return err == nil && (!r.isShared || slices.ContainsFunc(r.history, func(release upstream.Release) bool {
		_, ok := release.Files[available.platform]
		return ok
	}))
}

// lookUp returns the Package called name, whether or not it has a build for this
// platform. If its Recipe cannot be used, the error says why, and the candidate has
// everything but the Recipe.
func (available recipes) lookUp(name string) (candidate, error) {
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
		found.isPersonal, found.isOverride = true, inShared
		err = tooNew
	case available.personal.IsInvalid(name):
		found.isPersonal, found.isOverride = true, inShared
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
	if releases, ok := available.fetched[name]; ok && !found.isShared {
		found.history, found.isFetched = releases, true
	}
	found.Name = name
	return found, err
}

// noteOverride tells the user if r is an Override.
func (a App) noteOverride(r candidate) {
	if r.isOverride {
		fmt.Fprintf(a.Stderr, "Note: using the Override of %s in your Personal Catalogue, not the Shared Catalogue's Recipe\n", r.Name)
	}
}

// search lists the Packages that match text, with the newest version and the
// description if the Shared Catalogue tells.
func (a App) search(ctx context.Context, text string) error {
	available, err := a.openRecipes(ctx)
	if err != nil {
		return err
	}
	names, err := available.search(text)
	if err != nil {
		return err
	}
	if a.asJSON {
		if err := a.searchJSON(available, names); err != nil {
			return err
		}
	}
	if len(names) == 0 {
		return noMatch(text)
	}
	if a.asJSON {
		return nil
	}
	var rows [][]string
	for _, name := range names {
		if available.dir != "" {
			rows = append(rows, []string{name})
			continue
		}
		rows = append(rows, []string{name, available.status(name), available.description(name)})
	}
	for _, line := range alignColumns(rows) {
		if _, err := fmt.Fprintln(a.Stdout, line); err != nil {
			return err
		}
	}
	return nil
}

func noMatch(text string) error { return fmt.Errorf("no Package matches %q", text) }

// search returns the names of the Packages that match every word of text, in their
// name or description. Those that match by name alone come first.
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
	words := strings.Fields(strings.ToLower(text))
	var byName, byDescription []string
	for _, name := range names {
		description := strings.ToLower(available.description(name))
		inName, inEither := true, true
		for _, word := range words {
			isInName := strings.Contains(name, word)
			inName = inName && isInName
			inEither = inEither && (isInName || startsAWord(description, word))
		}
		if inName {
			byName = append(byName, name)
		} else if inEither {
			byDescription = append(byDescription, name)
		}
	}
	return append(byName, byDescription...), nil
}

// startsAWord reports whether prefix is in text other than in the middle of a word:
// "rust" is not in "untrusted".
func startsAWord(text, prefix string) bool {
	isInWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	first, _ := utf8.DecodeRuneInString(prefix)
	for i := range text {
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		if strings.HasPrefix(text[i:], prefix) && !(isInWord(before) && isInWord(first)) {
			return true
		}
	}
	return false
}

// description says what the Package called name is, or is "" if the Shared Catalogue
// does not tell. An Override is of the same Package, so it has the same one.
func (available recipes) description(name string) string {
	return available.shared.Packages[name].Description
}

// status tells what install would pick for a Package: the newest version in
// the Shared Catalogue, or the Personal Catalogue's Recipe. For the latter, the
// version is unknown without asking the Upstream. If the Recipe needs a newer punch,
// it tells that instead.
func (available recipes) status(name string) string {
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
