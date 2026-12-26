// Command punch is a per-user package manager for prebuilt Upstream releases.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/cli"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

// These are variables so that a build can set them with -ldflags "-X main.<name>=".
var (
	version = "dev" // the release workflow sets it
	// sharedCatalogueURL is set by tests only.
	sharedCatalogueURL = catalogue.SharedURL
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "punch: %v\n", err)
		os.Exit(1)
	}
	// An interrupt cancels the download, so that partial files are cleaned up.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	app := cli.App{
		Version:     version,
		Home:        filepath.Join(home, ".punch"),
		UserHome:    home,
		Catalogue:   os.Getenv(cli.CatalogueVariable),
		GitHubURL:   upstream.GitHubURL,
		NodeURL:     upstream.NodeURL,
		GoURL:       upstream.GoURL,
		AdoptiumURL: upstream.AdoptiumURL,
		DotnetURL:   upstream.DotnetURL,
		ZigURL:      upstream.ZigURL,
		RustURL:     upstream.RustURL,
		PythonURL:   upstream.PythonURL,
		Platform:    recipe.CurrentPlatform(),
		SearchPath:  os.Getenv("PATH"),
		Stdin:       os.Stdin,
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,

		SharedCatalogueURL: sharedCatalogueURL,
		Now:                time.Now,
	}
	os.Exit(app.Run(ctx, os.Args[1:]))
}
