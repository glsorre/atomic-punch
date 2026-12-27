package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime/debug"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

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
	a.isView = true
	a.onWarning = func(string) {} // each use that has a place for warnings sets it
	w := &viewWorker{app: a, ctx: viewCtx}
	program := tea.NewProgram(newViewModel(installed, w), tea.WithContext(viewCtx),
		tea.WithInput(a.Stdin), tea.WithOutput(a.Stdout), tea.WithoutSignalHandler())
	w.send = program.Send
	w.start(w.loadCatalogues)
	last, err := program.Run()
	cancel()
	w.running.Wait() // it cleans up its temporary files
	if ctx.Err() != nil {
		return errors.New("interrupted")
	}
	m, ok := last.(viewModel)
	if ok && m.crash != "" {
		return errors.New(m.crash)
	}
	if ok && err == nil && m.isChanging() && w.changeErr != nil {
		return fmt.Errorf("%s was cut short: %w", m.change.doing, w.changeErr)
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

// installedPackage is an installed Package before it is checked. Without a Version, it
// is one that is not installed.
type installedPackage struct {
	store.PackageVersion
	track    wanted.Track // "" if the Wanted List has none that is valid
	previous string       // the version that rollback would return to, or "" if there is none
}

func (p installedPackage) isInstalled() bool { return p.Version != "" }

func (a App) installedPackages() ([]installedPackage, error) {
	active, err := a.store().Active()
	if err != nil {
		return nil, err
	}
	var installed []installedPackage
	for _, p := range active {
		// Without a valid Track, decide tells what is wrong.
		track, _ := a.store().Track(p.Name)
		// Without a clear one, rollback tells what is wrong.
		previous, _ := a.store().Previous(p.Name)
		installed = append(installed, installedPackage{p, track, previous})
	}
	return installed, nil
}

// checkTimeout limits the time to ask an Upstream for its releases, so that a
// network that swallows requests does not keep the user waiting forever.
const checkTimeout = 30 * time.Second

// packageChecked says what upgrade would do with an installed Package.
type packageChecked struct {
	installed installedPackage
	decision
	lacksBuild bool // whether it stays only since what would replace it has no build
	err        error
}

// check finds out what upgrade would do with an installed Package.
func (a App) check(ctx context.Context, available recipes, p installedPackage) packageChecked {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	d, err := a.decide(ctx, available, p.PackageVersion)
	c := packageChecked{installed: p, decision: d, err: err}
	if !c.isOutdated() {
		return c
	}
	release, err := a.withFiles(ctx, d.recipe, d.release)
	if _, ok := errors.AsType[noBuild](err); ok { // upgrade would fail
		c.lacksBuild = true
		c.stays = fmt.Sprintf("%s stays at %s: %s has no build for %s", p.Name, p.Version, d.release.Version, a.Platform)
	} else if err != nil {
		c.err = cannotBringUpToDate(p.PackageVersion, err)
	} else {
		c.release = release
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
