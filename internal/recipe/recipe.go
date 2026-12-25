// Package recipe reads Recipes, the Catalogue's descriptions of Packages.
package recipe

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Platform names an operating system and architecture, such as "macos-arm64".
type Platform string

const (
	MacOSARM64 Platform = "macos-arm64"
	LinuxX8664 Platform = "linux-x86_64"
	LinuxARM64 Platform = "linux-arm64"
)

var supportedPlatforms = []Platform{MacOSARM64, LinuxX8664, LinuxARM64}

// CurrentPlatform is the platform this program runs on. On an unsupported one
// it returns a name that no Recipe can contain.
func CurrentPlatform() Platform {
	switch host := runtime.GOOS + "/" + runtime.GOARCH; host {
	case "darwin/arm64":
		return MacOSARM64
	case "linux/amd64":
		return LinuxX8664
	case "linux/arm64":
		return LinuxARM64
	default:
		return Platform(host)
	}
}

// VersionPlaceholder stands for the version in a Recipe's tag and file names.
const VersionPlaceholder = "{version}"

// Recipe says where a Package's Upstream publishes releases, which file suits
// each platform and which commands the Package provides.
type Recipe struct {
	Name   string `toml:"-"`
	GitHub GitHub `toml:"github"`
	// Files names each platform's file, which may contain VersionPlaceholder.
	// A .tar.gz, .tgz or .zip is unpacked; anything else is a bare executable.
	Files map[Platform]string `toml:"files"`
	// Commands maps each command to its path within the Package. The path
	// leaves out an archive's top directory if everything is inside that one,
	// and a bare executable's path is the Package's name. If a Recipe has no
	// commands, the Package provides one with its own name at that path.
	Commands map[string]string `toml:"commands"`
}

// GitHub locates an Upstream that publishes on GitHub Releases.
type GitHub struct {
	Repo string `toml:"repo"` // "owner/name"
	Tag  string `toml:"tag"`  // release tag, containing VersionPlaceholder
}

var (
	repoPattern    = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	commandPattern = regexp.MustCompile(`^\w[\w.+-]*$`)
)

// Parse reads the Recipe for the Package called name.
func Parse(name, text string) (Recipe, error) {
	r := Recipe{Name: name}
	meta, err := toml.Decode(text, &r)
	if err != nil {
		return Recipe{}, err
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return Recipe{}, fmt.Errorf("unknown key %s", unknown[0])
	}
	if len(r.Commands) == 0 {
		r.Commands = map[string]string{name: name}
	}
	if err := r.validate(); err != nil {
		return Recipe{}, err
	}
	return r, nil
}

func (r Recipe) validate() error {
	if !repoPattern.MatchString(r.GitHub.Repo) {
		return fmt.Errorf("github.repo must look like \"owner/name\", got %q", r.GitHub.Repo)
	}
	if strings.Count(r.GitHub.Tag, VersionPlaceholder) != 1 {
		return fmt.Errorf("github.tag must contain %s once, got %q", VersionPlaceholder, r.GitHub.Tag)
	}
	if len(r.Files) == 0 {
		return fmt.Errorf("files must name a file for at least one platform")
	}
	for platform, file := range r.Files {
		if !slices.Contains(supportedPlatforms, platform) {
			return fmt.Errorf("files names an unsupported platform %q", platform)
		}
		if file == "" {
			return fmt.Errorf("files.%s is empty", platform)
		}
	}
	for command, path := range r.Commands {
		if !commandPattern.MatchString(command) {
			return fmt.Errorf("commands has an invalid command name %q", command)
		}
		if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
			return fmt.Errorf("commands.%s must be a path within the Package, got %q", command, path)
		}
	}
	return nil
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Load reads the Recipe for the Package called name from a Catalogue directory.
func Load(catalogue, name string) (Recipe, error) {
	if !namePattern.MatchString(name) {
		return Recipe{}, fmt.Errorf("%q is not a valid Package name", name)
	}
	if _, err := os.Stat(catalogue); err != nil {
		return Recipe{}, fmt.Errorf("opening the Catalogue: %w", err)
	}
	path := filepath.Join(catalogue, name+".toml")
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Recipe{}, fmt.Errorf("no Recipe for %q in the Catalogue", name)
	}
	if err != nil {
		return Recipe{}, err
	}
	r, err := Parse(name, string(text))
	if err != nil {
		return Recipe{}, fmt.Errorf("invalid Recipe %s: %w", path, err)
	}
	return r, nil
}
