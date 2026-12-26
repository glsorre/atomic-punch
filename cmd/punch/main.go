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
		Home:       filepath.Join(home, ".punch"),
		UserHome:   home,
		Catalogue:  os.Getenv(cli.CatalogueVariable),
		GitHubURL:  upstream.GitHubURL,
		NodeURL:    upstream.NodeURL,
		GoURL:      upstream.GoURL,
		Platform:   recipe.CurrentPlatform(),
		SearchPath: os.Getenv("PATH"),
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,

		SharedCatalogueURL: catalogue.SharedURL,
		Now:                time.Now,
	}
	os.Exit(app.Run(ctx, os.Args[1:]))
}
