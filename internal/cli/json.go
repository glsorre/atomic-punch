package cli

import (
	"encoding/json"

	"github.com/glsorre/atomic-punch/internal/store"
	"github.com/glsorre/atomic-punch/internal/wanted"
)

// jsonFlag is accepted by jsonCommands. They then print their results as one JSON
// document. They print none if they fail before they have a result.
const jsonFlag = "--json"

var jsonCommands = []string{"list", "search", "info", "outdated"}

// The types below are what docs/json.md promises to keep: a field may be added, but
// not renamed or removed, nor may its type or meaning change. A field with no value
// is null, never left out.

type listedJSON struct {
	Name    string  `json:"name"`
	Version string  `json:"version"`
	Track   *string `json:"track"`
}

type foundJSON struct {
	Name          string  `json:"name"`
	Description   *string `json:"description"`
	NewestVersion *string `json:"newestVersion"`
	Catalogue     *string `json:"catalogue"`
	IsOverride    bool    `json:"isOverride"`
	Problem       *string `json:"problem"`
}

type outdatedJSON struct {
	Name       string  `json:"name"`
	Version    string  `json:"version"`
	NewVersion string  `json:"newVersion"`
	Track      *string `json:"track"`
	Catalogue  *string `json:"catalogue"`
	HasMoved   bool    `json:"hasMoved"`
}

type infoJSON struct {
	Name            string   `json:"name"`
	Description     *string  `json:"description"`
	Upstream        *string  `json:"upstream"`
	Catalogue       *string  `json:"catalogue"`
	IsOverride      bool     `json:"isOverride"`
	NewestVersion   *string  `json:"newestVersion"`
	Commands        []string `json:"commands"` // nil if unknown
	Version         *string  `json:"version"`
	IsWanted        *bool    `json:"isWanted"`
	Track           *string  `json:"track"`
	HasMoved        bool     `json:"hasMoved"`
	PreviousVersion *string  `json:"previousVersion"`
	SkippedVersion  *string  `json:"skippedVersion"`
	IsOutdated      *bool    `json:"isOutdated"`
	NewVersion      *string  `json:"newVersion"`
	Notes           []string `json:"notes"`
}

// printJSON prints document, in which a nil slice becomes null.
func (a App) printJSON(document any) error {
	encoder := json.NewEncoder(a.Stdout)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(document)
}

// orNull is nil, which JSON has as null, if text is "".
func orNull[T ~string](text T) *string {
	if text == "" {
		return nil
	}
	s := string(text)
	return &s
}

// catalogueJSON tells scripts which Catalogue r is from. A Catalogue directory in
// use instead of all others is neither.
func (available recipes) catalogueJSON(r candidate) *string {
	switch {
	case available.dir != "":
		return nil
	case r.isPersonal:
		return orNull("personal")
	default:
		return orNull("shared")
	}
}

func (a App) listJSON(active []store.PackageVersion) error {
	listed := make([]listedJSON, 0, len(active))
	for _, p := range active {
		track, err := a.store().Track(p.Name)
		if err != nil {
			a.warn(err.Error())
		}
		listed = append(listed, listedJSON{p.Name, p.Version, orNull(track)})
	}
	return a.printJSON(listed)
}

func (a App) searchJSON(available recipes, names []string) error {
	found := make([]foundJSON, 0, len(names))
	for _, name := range names {
		found = append(found, available.foundJSON(name))
	}
	return a.printJSON(found)
}

// foundJSON has what status tells of a Package, in parts.
func (available recipes) foundJSON(name string) foundJSON {
	r, err := available.lookUp(name)
	found := foundJSON{
		Name:        name,
		Description: orNull(available.description(name)),
		Catalogue:   available.catalogueJSON(r),
		IsOverride:  r.isOverride,
	}
	if newest, ok := newestOf(r.history, wanted.Latest, ""); ok {
		found.NewestVersion = orNull(newest.Version)
		if _, ok := newest.Files[available.platform]; !ok && err == nil {
			err = noBuild{name, newest.Version, available.platform}
		}
	}
	if err == nil {
		_, err = available.find(name)
	}
	if err != nil {
		found.Problem = orNull(err.Error())
	}
	return found
}

func (a App) outdatedJSON(available recipes, checked []packageChecked) error {
	outdated := []outdatedJSON{}
	for _, c := range checked {
		if c.isOutdated() {
			outdated = append(outdated, outdatedJSON{
				Name:       c.installed.Name,
				Version:    c.installed.Version,
				NewVersion: c.release.Version,
				Track:      orNull(c.track),
				Catalogue:  available.catalogueJSON(c.recipe),
				HasMoved:   c.hasMoved,
			})
		}
	}
	return a.printJSON(outdated)
}

// infoJSON prints what report has for the user, of which it takes the notes.
func (a App) infoJSON(available recipes, i packageInfo, newest newestFound, checked packageChecked, notes []string) error {
	document := infoJSON{
		Name:            i.name,
		Description:     orNull(i.description),
		Upstream:        orNull(i.upstream),
		IsOverride:      i.recipe.isOverride,
		NewestVersion:   orNull(newest.version),
		Commands:        i.commands,
		Version:         orNull(i.installed.Version),
		Track:           orNull(i.installed.track),
		HasMoved:        i.from != "",
		PreviousVersion: orNull(i.installed.previous),
		SkippedVersion:  orNull(i.skipped),
		Notes:           append([]string{}, notes...),
	}
	if i.catalogue != "" {
		document.Catalogue = available.catalogueJSON(i.recipe)
	}
	if isWanted, err := a.store().IsWanted(i.name); err == nil { // else a note says why
		document.IsWanted = &isWanted
	}
	if i.canCheck && checked.err == nil {
		isOutdated := checked.isOutdated()
		document.IsOutdated = &isOutdated
		if isOutdated {
			document.NewVersion = orNull(checked.release.Version)
		}
	}
	return a.printJSON(document)
}
