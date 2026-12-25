// Package catalogue publishes the Shared Catalogue: a single file holding every
// Recipe with its Package's known versions, so that clients need not ask each
// Upstream (see ADR 0002).
package catalogue

import (
	"encoding/json"
	"fmt"

	"github.com/glsorre/atomic-punch/internal/upstream"
)

// Format is the version of the published file's format. It must increase with
// any change that would mislead a client that does not know of it.
const Format = 1

// Shared is the content of the published file.
type Shared struct {
	Format   int                `json:"format"`
	Packages map[string]Package `json:"packages"`
}

// Package is what the Shared Catalogue knows of one Package.
type Package struct {
	// Recipe is the Recipe's TOML text, to be read with recipe.Parse. That way
	// a client that does not understand a Recipe finds out, and can still use
	// the others.
	Recipe string `json:"recipe"`
	// Releases are the known versions, newest first. Every file has a checksum.
	Releases []upstream.Release `json:"releases"`
}

// Parse reads the published file. It fails if the format is not the one that
// this program understands.
func Parse(text []byte) (Shared, error) {
	var header struct {
		Format int `json:"format"`
	}
	if err := json.Unmarshal(text, &header); err != nil {
		return Shared{}, fmt.Errorf("reading the Shared Catalogue: %w", err)
	}
	if header.Format != Format {
		return Shared{}, fmt.Errorf("the Shared Catalogue has format %d, but this program only understands format %d", header.Format, Format)
	}
	var shared Shared
	if err := json.Unmarshal(text, &shared); err != nil {
		return Shared{}, fmt.Errorf("reading the Shared Catalogue: %w", err)
	}
	return shared, nil
}
