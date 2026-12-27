package catalogue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/glsorre/atomic-punch/internal/recipe"
)

// Personal is the content of the user's Personal Catalogue. An invalid Recipe
// does not affect the others.
type Personal struct {
	Recipes map[string]recipe.Recipe // by Package name
	Invalid map[string]error         // by file name
	// TooNew has the Recipes that need a newer punch, by Package name.
	TooNew map[string]recipe.NeedsPunch
}

// Names lists the Packages that the Catalogue has a Recipe for, even if it is
// invalid or too new.
func (p Personal) Names() []string {
	names := slices.AppendSeq(slices.Collect(maps.Keys(p.Recipes)), maps.Keys(p.TooNew))
	for file := range p.Invalid {
		if name := packageName(file); recipe.CheckName(name) == nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// IsInvalid reports whether the Recipe for the Package called name is invalid.
func (p Personal) IsInvalid(name string) bool {
	return p.Invalid[name+recipeExtension] != nil
}

const recipeExtension = ".toml"

func packageName(file string) string { return strings.TrimSuffix(file, recipeExtension) }

// recipeFiles is what a directory of Recipes holds, by file name.
type recipeFiles struct {
	Texts      map[string]string `json:"texts"`
	Unreadable map[string]string `json:"unreadable,omitempty"` // the reason for each
}

func readRecipeFiles(dir string) (recipeFiles, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return recipeFiles{}, err
	}
	files := recipeFiles{map[string]string{}, map[string]string{}}
	for _, entry := range entries {
		name := entry.Name()
		if filepath.Ext(name) != recipeExtension || strings.HasPrefix(name, ".") || entry.IsDir() {
			continue
		}
		text, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			files.Unreadable[name] = err.Error()
			continue
		}
		files.Texts[name] = string(text)
	}
	return files, nil
}

// parse reads the Recipes. Its punch is as for recipe.Parse.
func (files recipeFiles) parse(punch string) Personal {
	p := Personal{map[string]recipe.Recipe{}, map[string]error{}, map[string]recipe.NeedsPunch{}}
	for file, reason := range files.Unreadable {
		p.Invalid[file] = errors.New(reason)
	}
	for file, text := range files.Texts {
		name := packageName(file)
		err := recipe.CheckName(name)
		var r recipe.Recipe
		if err == nil {
			r, err = recipe.Parse(name, text, punch)
		}
		if tooNew, ok := errors.AsType[recipe.NeedsPunch](err); ok {
			p.TooNew[name] = tooNew
		} else if err != nil {
			p.Invalid[file] = err
		} else {
			p.Recipes[name] = r
		}
	}
	return p
}

// PersonalSource is where the user keeps their Personal Catalogue: a directory
// or a git repository, with the Recipes at its top level.
type PersonalSource struct {
	Location string // as the user wrote it: a path or git URL
	Setting  string // tells the user where they wrote it
	UserHome string // what "~" stands for
	Punch    string // the version of the running punch, as for recipe.Parse
	// CopyPath is the local copy of a git repository's Recipes. Its
	// modification time is when it was last known to be current.
	CopyPath string
	Now      func() time.Time
	// Warn tells the user about a problem that does not stop Load.
	Warn func(message string)
	// Offline, if set, is called if the git repository cannot be fetched.
	Offline func()
	// WithoutTerminal keeps git and what it runs, such as ssh, from asking the user
	// anything on the terminal.
	WithoutTerminal bool
}

// personalCopy is the content of the file at CopyPath.
type personalCopy struct {
	URL    string      `json:"url"`
	Commit string      `json:"commit"`
	Files  recipeFiles `json:"files"`
}

// Load returns the Personal Catalogue. A directory is read as it is. For a git
// URL, it works like Local.Load.
func (s PersonalSource) Load(ctx context.Context, refresh Refresh) (Personal, error) {
	var files recipeFiles
	var err error
	if isGitURL(s.Location) {
		files, err = s.loadCopy(ctx, refresh)
	} else {
		var dir string
		if dir, err = s.dir(); err == nil {
			files, err = readRecipeFiles(dir)
		}
	}
	if err != nil {
		return Personal{}, err
	}
	return files.parse(s.Punch), nil
}

// scpPattern is git's short form of an SSH URL, such as "git@host:path".
var scpPattern = regexp.MustCompile(`^[\w.@-]+:`)

func isGitURL(location string) bool {
	return strings.Contains(location, "://") || scpPattern.MatchString(location)
}

// dir returns the path that Location stands for.
func (s PersonalSource) dir() (string, error) {
	if rest, ok := strings.CutPrefix(s.Location, "~"); ok && (rest == "" || rest[0] == '/') {
		return filepath.Join(s.UserHome, rest), nil
	}
	if filepath.IsAbs(s.Location) {
		return s.Location, nil
	}
	return "", fmt.Errorf("%q is neither a git URL nor a path that starts with / or ~/", s.Location)
}

// loadCopy returns the Recipes in the local copy, which it refreshes first if
// that is due.
func (s PersonalSource) loadCopy(ctx context.Context, refresh Refresh) (recipeFiles, error) {
	kept, checked, readErr := s.readCopy()
	if !refresh.isDue(checked, s.Now(), readErr) {
		return kept.Files, readErr
	}
	refreshCtx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	fresh, err := fetchRecipes(refreshCtx, s.Location, kept, s.WithoutTerminal)
	if err != nil && ctx.Err() == nil && s.Offline != nil {
		s.Offline()
	}
	switch {
	case err == nil:
		if err := writeCopy(s.CopyPath, fresh, s.Now()); err != nil {
			s.Warn(fmt.Sprintf("cannot keep a local copy of your Personal Catalogue: %v", err))
		}
		return fresh.Files, nil
	case ctx.Err() != nil:
		return recipeFiles{}, fmt.Errorf("refreshing your Personal Catalogue: %w", ctx.Err())
	case readErr == nil:
		s.Warn(fmt.Sprintf("cannot refresh your Personal Catalogue, set by %s; using the local copy from %s: %v", s.Setting, checked.Format(timeFormat), err))
		return kept.Files, nil
	case errors.Is(readErr, fs.ErrNotExist):
		return recipeFiles{}, fmt.Errorf("cannot fetch it, and there is no local copy yet: %w", err)
	default:
		return recipeFiles{}, fmt.Errorf("cannot fetch it, and the local copy is unusable (%w): %w", readErr, err)
	}
}

// readCopy returns the local copy and when it was last known to be current. One
// of another URL does not count.
func (s PersonalSource) readCopy() (personalCopy, time.Time, error) {
	info, err := os.Stat(s.CopyPath)
	if err != nil {
		return personalCopy{}, time.Time{}, err
	}
	text, err := os.ReadFile(s.CopyPath)
	if err != nil {
		return personalCopy{}, time.Time{}, err
	}
	var kept personalCopy
	if err := json.Unmarshal(text, &kept); err != nil {
		return personalCopy{}, time.Time{}, err
	}
	if kept.URL != s.Location {
		return personalCopy{}, time.Time{}, fs.ErrNotExist
	}
	return kept, info.ModTime(), nil
}
