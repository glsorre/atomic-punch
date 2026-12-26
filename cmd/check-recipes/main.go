// Command check-recipes installs every Package in a directory of Recipes and
// runs its commands. It leaves the user's own Packages and settings alone. It
// is run by .github/workflows/recipes.yml, and by hand to try out Recipes.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/glsorre/atomic-punch/internal/cli"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/recipecheck"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: check-recipes <directory of Recipes>")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := check(ctx, os.Args[1]); err != nil {
		fmt.Fprintf(os.Stderr, "\ncheck-recipes: these failed:\n%v\n", err)
		os.Exit(1)
	}
}

func check(ctx context.Context, recipes string) (err error) {
	// The Packages' programs inherit the environment, and must not get the token.
	token := os.Getenv("GITHUB_TOKEN")
	if err := os.Unsetenv("GITHUB_TOKEN"); err != nil {
		return err
	}
	home, err := os.MkdirTemp("", "check-recipes-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(home)) }()
	// Some of them write settings or caches there even for --version.
	if err := os.Setenv("HOME", home); err != nil {
		return err
	}
	return recipecheck.Run(ctx, cli.App{
		Home:        filepath.Join(home, ".punch"),
		UserHome:    home,
		Catalogue:   recipes,
		GitHubURL:   upstream.GitHubURL,
		GitHubToken: token,
		NodeURL:     upstream.NodeURL,
		GoURL:       upstream.GoURL,
		AdoptiumURL: upstream.AdoptiumURL,
		DotnetURL:   upstream.DotnetURL,
		ZigURL:      upstream.ZigURL,
		RustURL:     upstream.RustURL,
		PythonURL:   upstream.PythonURL,
		Platform:    recipe.CurrentPlatform(),
		SearchPath:  os.Getenv("PATH"),
		Now:         time.Now,
	}, os.Stdout)
}
