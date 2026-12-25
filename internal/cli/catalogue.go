package cli

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

// recipes is where a command finds the Recipes of Packages.
type recipes struct {
	dir      string           // a Catalogue directory to use instead of the Shared Catalogue, or ""
	shared   catalogue.Shared // empty if dir is set
	platform recipe.Platform
}

// candidate is a Package that can be installed.
type candidate struct {
	recipe.Recipe
	isShared bool // whether it is from the Shared Catalogue
	// history has the releases that the Shared Catalogue knows, newest first.
	history []upstream.Release
}

// openRecipes gets the Recipes ready for use, refreshing the local copy of the
// Shared Catalogue if that is due. A command calls it once, so that it makes at
// most one request however many Packages it handles.
func (a App) openRecipes(ctx context.Context) (recipes, error) {
	available := recipes{dir: a.Catalogue, platform: a.Platform}
	if available.dir != "" {
		return available, nil
	}
	var err error
	available.shared, err = catalogue.Local{
		Path: filepath.Join(a.Home, "shared-catalogue.json"),
		URL:  a.SharedCatalogueURL,
		Now:  a.Now,
		Warn: a.warn,
	}.Load(ctx, a.refresh)
	return available, err
}

// find returns the Package called name, which must have a build for this
// platform.
func (available recipes) find(name string) (candidate, error) {
	var found candidate
	var err error
	if available.dir != "" {
		found.Recipe, err = recipe.Load(available.dir, name)
	} else {
		found.isShared = true
		found.history = available.shared.Packages[name].Releases
		found.Recipe, err = available.shared.Recipe(name)
	}
	if err != nil {
		return candidate{}, err
	}
	if _, ok := found.Files[available.platform]; !ok {
		return candidate{}, fmt.Errorf("%s has no build for %s", name, available.platform)
	}
	return found, nil
}

// search lists the Packages whose name contains text, with the newest version
// if the Shared Catalogue tells.
func (a App) search(ctx context.Context, text string) error {
	available, err := a.openRecipes(ctx)
	if err != nil {
		return err
	}
	names := slices.Sorted(maps.Keys(available.shared.Packages))
	if available.dir != "" {
		if names, err = recipe.Names(available.dir); err != nil {
			return err
		}
	}
	names = slices.DeleteFunc(names, func(name string) bool {
		return !strings.Contains(name, strings.ToLower(text))
	})
	if len(names) == 0 {
		return fmt.Errorf("no Package matches %q", text)
	}
	table := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for _, name := range names {
		if available.dir != "" {
			fmt.Fprintln(table, name)
			continue
		}
		fmt.Fprintf(table, "%s\t%s\n", name, available.newestVersion(name))
	}
	return table.Flush()
}

// newestVersion describes the newest version of a Package in the Shared
// Catalogue, which is what install would pick.
func (available recipes) newestVersion(name string) string {
	releases := available.shared.Packages[name].Releases
	if len(releases) == 0 {
		return ""
	}
	if _, ok := releases[0].Files[available.platform]; !ok {
		return fmt.Sprintf("%s has no build for %s", releases[0].Version, available.platform)
	}
	return releases[0].Version
}
