// Package cli implements the punch command.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"text/tabwriter"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/store"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

// CatalogueVariable is the environment variable naming the Catalogue
// directory to use. It is a developer setting until Catalogues can be registered.
const CatalogueVariable = "PUNCH_CATALOGUE"

const usage = `Usage:
  punch install <name>   Install the newest version of a Package
  punch list             List installed Packages

` + CatalogueVariable + ` must name a Catalogue directory of TOML Recipes.
`

// shellSetup explains how to have man pages and completions found. Its
// argument is the Store's share directory.
const shellSetup = `Man pages and shell completions are linked in %[1]s.
  man:  finds them through your PATH; only if you set MANPATH, add %[1]s/man to it
  bash: install bash-completion 2 and add this to ~/.bashrc:
          export XDG_DATA_DIRS="%[1]s:${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
  zsh:  add this to ~/.zshrc, before any other use of compinit:
          fpath=("%[1]s/zsh/site-functions" $fpath)
          autoload -Uz compinit && compinit
  fish: add this to ~/.config/fish/config.fish:
          set -a fish_complete_path "%[1]s/fish/vendor_completions.d"
`

// App is the punch command and its surroundings.
type App struct {
	Home       string // where Packages are installed, normally ~/.punch
	Catalogue  string // directory of Recipes
	GitHubURL  string // base URL of the GitHub API
	Platform   recipe.Platform
	SearchPath string // the user's PATH
	Stdout     io.Writer
	Stderr     io.Writer
}

// Run executes one command line, without the program name, and returns the
// exit code.
func (a App) Run(ctx context.Context, args []string) int {
	var command string
	if len(args) > 0 {
		command = args[0]
	}
	var err error
	switch {
	case command == "install" && len(args) == 2:
		err = a.install(ctx, args[1])
	case command == "list" && len(args) == 1:
		err = a.list()
	case command == "help" || command == "--help" || command == "-h":
		fmt.Fprint(a.Stdout, usage+"\n")
		fmt.Fprintf(a.Stdout, shellSetup, store.Store{Root: a.Home}.ShareDir())
	default:
		fmt.Fprint(a.Stderr, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintf(a.Stderr, "punch: %v\n", err)
		return 1
	}
	return 0
}

func (a App) install(ctx context.Context, name string) error {
	if a.Catalogue == "" {
		return fmt.Errorf("no Catalogue: set %s to a directory of Recipes", CatalogueVariable)
	}
	r, err := recipe.Load(a.Catalogue, name)
	if err != nil {
		return err
	}
	version, file, err := a.newest(ctx, r)
	if err != nil {
		return err
	}
	s := store.Store{Root: a.Home, Warn: func(message string) {
		fmt.Fprintf(a.Stderr, "Warning: %s\n", message)
	}}
	hadShare := exists(s.ShareDir())
	err = s.Install(ctx, store.Release{
		PackageVersion:      store.PackageVersion{Name: r.Name, Version: version},
		FileName:            file.Name,
		SHA256:              file.SHA256,
		Commands:            r.Commands,
		Man:                 r.Man,
		Completions:         r.Completions,
		GenerateCompletions: r.GenerateCompletions,
	}, func() (io.ReadCloser, error) {
		fmt.Fprintf(a.Stderr, "Downloading %s\n", file.URL)
		return download(ctx, file.URL)
	})
	if err != nil {
		return fmt.Errorf("installing %s %s: %w", r.Name, version, err)
	}
	fmt.Fprintf(a.Stdout, "Installed %s %s\n", r.Name, version)
	onPath := slices.ContainsFunc(filepath.SplitList(a.SearchPath), func(dir string) bool {
		return filepath.Clean(dir) == s.BinDir()
	})
	if !onPath {
		fmt.Fprintf(a.Stderr, "%[1]s is not on your PATH. Add this to your shell's startup file:\n  export PATH=\"%[1]s:$PATH\"\n", s.BinDir())
	}
	// Once is enough: help repeats it.
	if !hadShare && exists(s.ShareDir()) {
		fmt.Fprintf(a.Stderr, shellSetup, s.ShareDir())
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// newest finds the newest version of a Package and its file for this platform.
// It asks the Upstream directly; ADR 0002 has the Shared Catalogue replace that
// for all but Personal Catalogues and old versions.
func (a App) newest(ctx context.Context, r recipe.Recipe) (version string, file upstream.File, err error) {
	fail := func(err error) (string, upstream.File, error) {
		return "", upstream.File{}, err
	}
	if _, ok := r.Files[a.Platform]; !ok {
		return fail(fmt.Errorf("%s has no build for %s", r.Name, a.Platform))
	}
	releases, err := upstream.Client{GitHubURL: a.GitHubURL}.Releases(ctx, r)
	if err != nil {
		return fail(err)
	}
	if len(releases) == 0 {
		return fail(fmt.Errorf("%s has no installable release", r.Name))
	}
	version = releases[0].Version
	file, ok := releases[0].Files[a.Platform]
	if !ok {
		return fail(fmt.Errorf("%s %s has no build for %s", r.Name, version, a.Platform))
	}
	if file.SHA256 == "" {
		return fail(fmt.Errorf("cannot verify %s %s: its Upstream publishes no SHA-256 checksum", r.Name, version))
	}
	return version, file, nil
}

func download(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Join(fmt.Errorf("downloading %s: %s", url, resp.Status), resp.Body.Close())
	}
	return resp.Body, nil
}

func (a App) list() error {
	active, err := store.Store{Root: a.Home}.Active()
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	for _, p := range active {
		fmt.Fprintf(table, "%s\t%s\n", p.Name, p.Version)
	}
	return table.Flush()
}
