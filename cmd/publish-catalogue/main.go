// Command publish-catalogue updates the Shared Catalogue's published files. It is
// run by .github/workflows/shared-catalogue.yml, not by users.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/upstream"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: publish-catalogue <directory of Recipes> <directory of published files>")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client := upstream.Client{
		GitHubURL:   upstream.GitHubURL,
		GitHubToken: os.Getenv("GITHUB_TOKEN"),
		NodeURL:     upstream.NodeURL,
		GoURL:       upstream.GoURL,
		AdoptiumURL: upstream.AdoptiumURL,
		DotnetURL:   upstream.DotnetURL,
		ZigURL:      upstream.ZigURL,
		RustURL:     upstream.RustURL,
		PythonURL:   upstream.PythonURL,
	}
	if err := catalogue.Publish(ctx, client, os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintf(os.Stderr, "publish-catalogue: %v\n", err)
		os.Exit(1)
	}
}
