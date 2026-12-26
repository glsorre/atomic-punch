package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime/debug"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/store"
	"github.com/glsorre/atomic-punch/internal/wanted"
)

// hasTerminal reports whether the user can use a full-screen view.
func (a App) hasTerminal() bool {
	isTerminal := func(stream any) bool {
		file, ok := stream.(term.File)
		return ok && term.IsTerminal(file.Fd())
	}
	return isTerminal(a.Stdin) && isTerminal(a.Stdout)
}

// browse shows the full-screen view until the user quits.
func (a App) browse(ctx context.Context) error {
	installed, err := a.installedPackages()
	if err != nil {
		return err
	}
	viewCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	program := tea.NewProgram(newViewModel(installed), tea.WithContext(viewCtx),
		tea.WithInput(a.Stdin), tea.WithOutput(a.Stdout), tea.WithoutSignalHandler())
	// The view stays responsive since it leaves all that may take long to this.
	var background sync.WaitGroup
	background.Go(func() {
		defer reportCrash(program.Send)
		a.loadView(viewCtx, installed, program.Send)
	})
	last, err := program.Run()
	cancel()
	background.Wait() // it cleans up its temporary files
	if ctx.Err() != nil {
		return errors.New("interrupted")
	}
	if m, ok := last.(viewModel); ok && m.crash != "" {
		return errors.New(m.crash)
	}
	return err
}

// crashed makes the view quit. It says what went wrong.
type crashed string

// reportCrash is to be deferred by each goroutine that works for the view. A
// panic would end punch without restoring the terminal.
func reportCrash(send func(tea.Msg)) {
	if reason := recover(); reason != nil {
		send(crashed(fmt.Sprintf("crashed: %v\n%s", reason, debug.Stack())))
	}
}

// installedPackage is an installed Package as the view first knows it.
type installedPackage struct {
	store.PackageVersion
	track wanted.Track // "" if the Wanted List has none that is valid
}

func (a App) installedPackages() ([]installedPackage, error) {
	active, err := a.store().Active()
	if err != nil {
		return nil, err
	}
	var installed []installedPackage
	for _, p := range active {
		// Without a valid Track, decide tells what is wrong.
		track, _ := a.store().Track(p.Name)
		installed = append(installed, installedPackage{p, track})
	}
	return installed, nil
}

// These tell the view what loadView has found.
type (
	// cataloguesLoaded has the Catalogues.
	cataloguesLoaded struct {
		isRefreshing bool // whether these are the local copies, and newer ones follow
		available    recipes
		warnings     []string
		err          error // set if there are none to use
	}
	// packageChecked says what upgrade would do with an installed Package.
	packageChecked struct {
		name string
		decision
		err error
	}
)

// loadView gets the Catalogues ready and checks which of the installed Packages
// are outdated.
func (a App) loadView(ctx context.Context, installed []installedPackage, send func(tea.Msg)) {
	kept := cataloguesLoaded{isRefreshing: true}
	a.isView = true
	a.onWarning = func(string) {} // any that matters comes again
	a.refresh = catalogue.RefreshNever
	if kept.available, kept.err = a.openRecipes(ctx); kept.err == nil {
		send(kept)
	}
	var loaded cataloguesLoaded
	a.refresh = catalogue.RefreshIfDue
	a.onWarning = func(message string) { loaded.warnings = append(loaded.warnings, message) }
	loaded.available, loaded.err = a.openRecipes(ctx)
	send(loaded)
	var checks sync.WaitGroup
	for _, p := range installed {
		checks.Go(func() {
			defer reportCrash(send)
			checked := packageChecked{name: p.Name, err: loaded.err}
			if loaded.err == nil {
				checked = a.check(ctx, loaded.available, p.PackageVersion)
			}
			send(checked)
		})
	}
	checks.Wait()
}

// checkTimeout limits the time to ask an Upstream for its releases, so that a
// network that swallows requests does not keep the user waiting forever.
const checkTimeout = 30 * time.Second

// check finds out what upgrade would do with an installed Package.
func (a App) check(ctx context.Context, available recipes, p store.PackageVersion) packageChecked {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	d, err := a.decide(ctx, available, p)
	c := packageChecked{p.Name, d, err}
	if c.isOutdated() && !a.hasBuild(d.release) { // upgrade would fail
		c.stays = fmt.Sprintf("%s stays at %s: %s has no build for %s", p.Name, p.Version, d.release.Version, a.Platform)
	}
	return c
}

// isOffline reports whether the check failed since the Upstream is out of reach.
func (c packageChecked) isOffline() bool {
	var unreachable *url.Error
	return errors.As(c.err, &unreachable)
}

func (c packageChecked) isOutdated() bool { return c.err == nil && c.stays == "" }

// explanation tells the user why the Package is not outdated.
func (c packageChecked) explanation() string {
	if c.err != nil {
		return c.err.Error()
	}
	return c.stays
}
