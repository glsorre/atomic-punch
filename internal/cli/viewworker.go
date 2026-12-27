package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

// viewWorker does all that may take long for the full-screen view, so that the
// view stays responsive. It sends the view what comes of it.
type viewWorker struct {
	app     App
	ctx     context.Context // ends when the user quits
	send    func(tea.Msg)
	running sync.WaitGroup
	// loading is held while the Catalogues are loaded, so that a change does not
	// refresh them again while they are being refreshed.
	loading sync.Mutex
	// changeErr is what the last change failed with, for when the view has gone.
	// It may be read once nothing is running.
	changeErr error
}

// These tell the view what its worker has done.
type (
	// cataloguesLoaded has the Catalogues.
	cataloguesLoaded struct {
		isRefreshing bool // whether these are the local copies, and newer ones follow
		available    recipes
		statuses     map[string]string // by Package name; the view needs them often, and each takes long
		warnings     []string
		err          error // set if there are none to use
	}
	// infoGathered answers startInfo.
	infoGathered struct {
		request int
		info    packageInfo
		err     error
	}
	// newestAnswered answers startFindNewest.
	newestAnswered struct {
		catalogues *cataloguesLoaded
		name       string
		newest     newestFound
	}
	// changePrinted is text that a command would have printed.
	changePrinted string
	// downloadProgress is how much of a file has arrived, in bytes. It is zero
	// if no download is under way.
	downloadProgress struct {
		done, total int64 // total is -1 if unknown
	}
	// changeDone says that a change has ended.
	changeDone struct {
		err       error
		installed []installedPackage // what is now installed, unless listErr is set
		listErr   error
	}
)

// start does work in the background.
func (w *viewWorker) start(work func()) {
	w.running.Go(func() {
		defer reportCrash(w.send)
		work()
	})
}

// loadCatalogues sends the local copies of the Catalogues, if there are any, and
// then refreshed ones.
func (w *viewWorker) loadCatalogues() {
	w.loading.Lock()
	defer w.loading.Unlock()
	if kept := w.openCatalogues(catalogue.RefreshNever); kept.err == nil {
		kept.isRefreshing = true
		kept.warnings = nil // any that matters comes again
		w.send(kept)
	}
	w.send(w.openCatalogues(catalogue.RefreshIfDue))
}

func (w *viewWorker) openCatalogues(refresh catalogue.Refresh) cataloguesLoaded {
	var loaded cataloguesLoaded
	a := w.app
	a.refresh = refresh
	a.onWarning = func(message string) { loaded.warnings = append(loaded.warnings, message) }
	loaded.available, loaded.err = a.openRecipes(w.ctx)
	if loaded.err != nil {
		return loaded
	}
	names, _ := loaded.available.search("") // the view's own search tells what is wrong
	loaded.statuses = make(map[string]string, len(names))
	for _, name := range names {
		loaded.statuses[name] = loaded.available.status(name)
	}
	return loaded
}

// startCheck checks whether p is outdated.
func (w *viewWorker) startCheck(available recipes, p installedPackage) {
	w.start(func() { w.send(w.app.check(w.ctx, available, p)) })
}

// startInfo finds out about the Package called name, with the Catalogues in loaded,
// which is nil if there are none yet. It does not ask the Package's Upstream.
func (w *viewWorker) startInfo(loaded *cataloguesLoaded, name string, request int) {
	w.start(func() {
		gathered := infoGathered{request: request}
		if loaded == nil {
			loaded = &cataloguesLoaded{err: errors.New("the Catalogues are not loaded yet")}
		}
		gathered.info, gathered.err = w.app.gatherInfo(loaded.available, loaded.err, name)
		w.send(gathered)
	})
}

// startFindNewest finds the newest version of r, which is from the Catalogues in loaded.
func (w *viewWorker) startFindNewest(loaded *cataloguesLoaded, r candidate) {
	w.start(func() { w.send(newestAnswered{loaded, r.Name, w.app.findNewest(w.ctx, r)}) })
}

// startChange runs a command that changes Packages. The view gets what it prints
// and the Catalogues it uses. There must be only one at a time.
func (w *viewWorker) startChange(command func(context.Context, App) error) {
	w.start(func() {
		a := w.app
		printed := printer(func(text string) { w.send(changePrinted(text)) })
		a.Stdout, a.Stderr = printed, printed
		a.onWarning = func(message string) { fmt.Fprintf(printed, "Warning: %s\n", message) }
		a.onDownload = func(p downloadProgress) { w.send(p) }
		a.loadRecipes = func(context.Context) (recipes, error) {
			w.loading.Lock()
			defer w.loading.Unlock()
			loaded := w.openCatalogues(catalogue.RefreshIfDue)
			for _, warning := range loaded.warnings {
				a.onWarning(warning)
			}
			if loaded.err == nil { // else the view keeps those it has
				w.send(loaded)
			}
			return loaded.available, loaded.err
		}
		done := changeDone{err: command(w.ctx, a)}
		w.changeErr = done.err
		done.installed, done.listErr = a.installedPackages()
		w.send(done)
	})
}

// printer is a Writer that passes on each text written to it.
type printer func(text string)

func (p printer) Write(text []byte) (int, error) {
	p(string(text))
	return len(text), nil
}

// progressInterval is the least time between two reports on a download.
const progressInterval = 100 * time.Millisecond

// watchedDownload reports how much of the Content has been read.
type watchedDownload struct {
	upstream.Content
	report   func(downloadProgress)
	done     int64
	reported time.Time
}

func (d *watchedDownload) Read(buffer []byte) (int, error) {
	n, err := d.Content.Read(buffer)
	d.done += int64(n)
	if err == io.EOF {
		d.report(downloadProgress{}) // the rest is work on this machine
	} else if time.Since(d.reported) >= progressInterval {
		d.reported = time.Now()
		d.report(downloadProgress{d.done, d.Size})
	}
	return n, err
}
