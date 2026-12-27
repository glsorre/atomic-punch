package cli

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"text/tabwriter"
)

// outdated lists the installed Packages that upgrade would change, with the
// active version and the one to replace it. It changes no Package. Only the list
// goes to Stdout, so that a script can tell whether there is any.
func (a App) outdated(ctx context.Context) error {
	installed, err := a.installedPackages()
	if err != nil {
		return err
	}
	if len(installed) == 0 {
		fmt.Fprintln(a.Stderr, "Nothing is installed")
		return nil
	}
	available, err := a.openRecipes(ctx)
	if err != nil {
		return err
	}
	checked := a.checkAll(ctx, available, installed)
	if ctx.Err() != nil {
		return errors.New("interrupted")
	}
	outdated, failed := 0, 0
	table := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for _, c := range checked {
		if !c.isOutdated() {
			continue
		}
		outdated++
		fmt.Fprintf(table, "%s\t%s\t%s", c.installed.Name, c.installed.Version, c.release.Version)
		if c.hasMoved { // so that version may not be newer
			fmt.Fprintf(table, "\tfrom %s", c.recipe.catalogueName())
		}
		fmt.Fprintln(table)
	}
	if err := table.Flush(); err != nil {
		return err
	}
	for _, c := range checked {
		if c.err != nil {
			fmt.Fprintf(a.Stderr, "punch: %v\n", c.err)
			failed++
		} else if c.lacksBuild {
			fmt.Fprintln(a.Stderr, c.stays)
		}
	}
	if failed > 0 {
		return fmt.Errorf("could not check %d of %d Packages", failed, len(checked))
	}
	if outdated == 0 {
		fmt.Fprintln(a.Stderr, "Nothing to upgrade")
	}
	return nil
}

// checkAll checks the packages at the same time, and returns the results in the
// same order.
func (a App) checkAll(ctx context.Context, available recipes, packages []installedPackage) []packageChecked {
	checked := make([]packageChecked, len(packages))
	var running sync.WaitGroup
	for i, p := range packages {
		running.Go(func() { checked[i] = a.check(ctx, available, p) })
	}
	running.Wait()
	return checked
}
