// Package recipe reads Recipes, the Catalogue's descriptions of Packages.
package recipe

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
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
	Name string `toml:"-"`
	// MinimumPunch is the oldest release of punch that can use the Recipe, such as
	// "0.5.0", or "" if it does not say. Parse has checked it.
	MinimumPunch string `toml:"minimum-punch"`
	// A Recipe has either GitHub or Site.
	GitHub GitHub `toml:"github"`
	Site   Site   `toml:"site"`
	// Files names each platform's file, which may contain VersionPlaceholder.
	// For AdoptiumSite and PythonSite they are path.Match patterns, because their file
	// names also have a build number or date, which is not part of the version.
	// A .tar.gz, .tgz, .tar.bz2, .tbz2, .tar.xz or .zip is unpacked. Anything else is a
	// bare executable, which is decompressed if it is a .gz or .bz2.
	Files map[Platform]string `toml:"files"`
	// Roots names the directory in a platform's archive that is the Package, for
	// an Upstream that lays out its archives differently for each. It leaves out
	// the top directory as Commands does. What is outside it is not kept.
	Roots map[Platform]string `toml:"roots"`
	// Merge names the directories in an archive whose contents together are the
	// Package, for an Upstream that keeps each component in one of its own. They are
	// path.Match patterns, each for exactly one directory, and leave out the top
	// directory as Roots does. If the platform has a root, they are within that.
	// Files directly in such a directory are about the component, and are not kept.
	// Nor is what is outside of them all.
	Merge []string `toml:"merge"`
	// ExtraFiles adds other files of the release to the Package. It maps the path
	// within the Package where each belongs to its name, which may contain
	// VersionPlaceholder. An archive is unpacked as those in Files are, and the path
	// is that of its directory. Anything else is kept as it is, even if it is
	// compressed, as man pages may be. Only an Upstream on GitHub can have them. A release
	// that lacks one can be installed without it.
	ExtraFiles map[string]string `toml:"extra-files"`
	// Commands maps each command to its path within the Package. The path
	// leaves out an archive's top directory if everything is inside that one,
	// and a bare executable's path is the Package's name. If a Recipe has no
	// commands, the Package provides one with its own name at that path.
	Commands map[string]string `toml:"commands"`
	// PlatformCommands has the paths of those Commands that a platform's file has
	// elsewhere than Commands says.
	PlatformCommands map[Platform]map[string]string `toml:"platform-commands"`
	// Man holds the man pages' paths within the Package, as path.Match
	// patterns. Each ends in the manual section, such as "doc/*.1".
	Man []string `toml:"man"`
	// PlatformMan has man pages that only a platform's file has, or has elsewhere
	// than the others do. They are in addition to Man.
	PlatformMan map[Platform][]string `toml:"platform-man"`
	// Completions maps a command to its bundled completion file for each shell.
	Completions map[string]map[Shell]string `toml:"completions"`
	// GenerateCompletions is for commands with no bundled completions. It maps
	// a command to the arguments, containing ShellPlaceholder, that make it
	// print them. This and GenerateMan are the only things that a Recipe can run.
	GenerateCompletions map[string][]string `toml:"generate-completions"`
	// CompletionShells names the shells that a command in GenerateCompletions can
	// print completions for, if those are not all of Shells.
	CompletionShells map[string][]Shell `toml:"completion-shells"`
	// GenerateMan is for man pages that the Package does not have as files. It maps
	// a command to the arguments that make it write them to DirectoryPlaceholder. If
	// they do not contain that, the command prints a single page, its own.
	GenerateMan map[string][]string `toml:"generate-man"`
	// NPM is the path within the Package of the npm that it bundles, if any.
	// That npm is set up to install global programs outside the Package.
	NPM string `toml:"npm"`
}

// Upstream identifies where the Package is published, such as
// "github.com/owner/name" or "nodejs.org".
func (r Recipe) Upstream() string {
	if r.Site != "" {
		return string(r.Site)
	}
	return "github.com/" + r.GitHub.Repo
}

// CommandsOn maps each command to its path within the Package on platform.
func (r Recipe) CommandsOn(platform Platform) map[string]string {
	commands := maps.Clone(r.Commands)
	maps.Copy(commands, r.PlatformCommands[platform])
	return commands
}

// Site names an Upstream whose versions come from an index in its own format,
// rather than from GitHub's API. Most publish on their own site.
type Site string

const (
	NodeSite     Site = "nodejs.org"
	GoSite       Site = "go.dev"
	AdoptiumSite Site = "adoptium.net" // Eclipse Temurin, a build of Java
	DotnetSite   Site = "dotnet.microsoft.com"
	ZigSite      Site = "ziglang.org"
	RustSite     Site = "static.rust-lang.org"
	// PythonSite has Astral's builds of CPython, since Python publishes none that are
	// portable (see ADR 0003). GitHub's API is too slow for its releases of about 1000
	// files each, so they come from an index that Astral keeps.
	PythonSite Site = "github.com/astral-sh/python-build-standalone"
)

var sites = []Site{NodeSite, GoSite, AdoptiumSite, DotnetSite, ZigSite, RustSite, PythonSite}

// ShellPlaceholder stands for the Shell in arguments that generate completions.
const ShellPlaceholder = "{shell}"

// DirectoryPlaceholder stands for an empty directory in arguments that generate man
// pages. Subdirectories may be made in it.
const DirectoryPlaceholder = "{directory}"

// Shell names a shell that commands can have completions for.
type Shell string

const (
	Bash Shell = "bash"
	Zsh  Shell = "zsh"
	Fish Shell = "fish"
)

// Shells lists every supported Shell.
var Shells = []Shell{Bash, Zsh, Fish}

// GitHub locates an Upstream that publishes on GitHub Releases.
type GitHub struct {
	Repo string `toml:"repo"` // "owner/name"
	Tag  string `toml:"tag"`  // release tag, containing VersionPlaceholder
	// PrereleaseVersions is for an Upstream whose normal releases have versions such as
	// "1.0.0-rc.1", which are left out otherwise. What it marks as a prerelease on
	// GitHub is left out regardless.
	PrereleaseVersions bool `toml:"prerelease-versions"`
}

var (
	repoPattern    = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	commandPattern = regexp.MustCompile(`^\w[\w.+-]*$`)
	manPattern     = regexp.MustCompile(`\.[1-9](\.gz)?$`)
)

// IsManPage reports whether a file or pattern ends in a manual section, such as
// "demo.1" or "demo.1.gz".
func IsManPage(name string) bool { return manPattern.MatchString(name) }

// Parse reads the Recipe for the Package called name. The version of the running
// punch is punch, which may be that of a development build, or NoRelease. If the
// Recipe needs a newer one, the error is a NeedsPunch, whatever else is in it.
func Parse(name, text, punch string) (Recipe, error) {
	if err := checkMinimumPunch(text, punch); err != nil {
		return Recipe{}, err
	}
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
	if err := r.validateUpstream(); err != nil {
		return err
	}
	if r.NPM != "" && !isWithinPackage(r.NPM) {
		return fmt.Errorf("npm must be a path within the Package, got %q", r.NPM)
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
		if _, err := path.Match(file, ""); err != nil && (r.Site == AdoptiumSite || r.Site == PythonSite) {
			return fmt.Errorf("files.%s is an invalid pattern %q", platform, file)
		}
	}
	for platform, root := range r.Roots {
		if _, ok := r.Files[platform]; !ok {
			return fmt.Errorf("roots.%s is not for one of the Recipe's files", platform)
		}
		if !isWithinPackage(root) {
			return fmt.Errorf("roots.%s must be a path within the archive, got %q", platform, root)
		}
	}
	for _, pattern := range r.Merge {
		if _, err := path.Match(pattern, ""); err != nil {
			return fmt.Errorf("merge has an invalid pattern %q", pattern)
		}
		if !isWithinPackage(pattern) {
			return fmt.Errorf("merge must have paths within the archive, got %q", pattern)
		}
	}
	for path, file := range r.ExtraFiles {
		if r.Site != "" {
			return errors.New("extra-files is only for an Upstream on GitHub")
		}
		if !isWithinPackage(path) {
			return fmt.Errorf("extra-files must have paths within the Package, got %q", path)
		}
		if file == "" {
			return fmt.Errorf("extra-files.%q is empty", path)
		}
	}
	for command, path := range r.Commands {
		if !commandPattern.MatchString(command) {
			return fmt.Errorf("commands has an invalid command name %q", command)
		}
		if !isWithinPackage(path) {
			return fmt.Errorf("commands.%s must be a path within the Package, got %q", command, path)
		}
	}
	for platform, commands := range r.PlatformCommands {
		if _, ok := r.Files[platform]; !ok {
			return fmt.Errorf("platform-commands.%s is not for one of the Recipe's files", platform)
		}
		for command, path := range commands {
			if _, ok := r.Commands[command]; !ok {
				return fmt.Errorf("platform-commands.%s.%s is not one of the Recipe's commands", platform, command)
			}
			if !isWithinPackage(path) {
				return fmt.Errorf("platform-commands.%s.%s must be a path within the Package, got %q", platform, command, path)
			}
		}
	}
	if err := validateMan("man", r.Man); err != nil {
		return err
	}
	for platform, patterns := range r.PlatformMan {
		if _, ok := r.Files[platform]; !ok {
			return fmt.Errorf("platform-man.%s is not for one of the Recipe's files", platform)
		}
		if err := validateMan(fmt.Sprintf("platform-man.%s", platform), patterns); err != nil {
			return err
		}
	}
	for command, files := range r.Completions {
		if _, ok := r.Commands[command]; !ok {
			return fmt.Errorf("completions.%s is not for one of the Recipe's commands", command)
		}
		for shell, path := range files {
			if !slices.Contains(Shells, shell) {
				return fmt.Errorf("completions.%s names an unsupported shell %q", command, shell)
			}
			if !isWithinPackage(path) {
				return fmt.Errorf("completions.%s.%s must be a path within the Package, got %q", command, shell, path)
			}
		}
	}
	for command, args := range r.GenerateCompletions {
		if _, ok := r.Commands[command]; !ok {
			return fmt.Errorf("generate-completions.%s is not one of the Recipe's commands", command)
		}
		if _, ok := r.Completions[command]; ok {
			return fmt.Errorf("%s has both completions and generate-completions", command)
		}
		if !strings.Contains(strings.Join(args, " "), ShellPlaceholder) {
			return fmt.Errorf("generate-completions.%s must contain %s", command, ShellPlaceholder)
		}
	}
	for command, shells := range r.CompletionShells {
		if _, ok := r.GenerateCompletions[command]; !ok {
			return fmt.Errorf("completion-shells.%s is not one of the commands in generate-completions", command)
		}
		if len(shells) == 0 {
			return fmt.Errorf("completion-shells.%s is empty", command)
		}
		for _, shell := range shells {
			if !slices.Contains(Shells, shell) {
				return fmt.Errorf("completion-shells.%s names an unsupported shell %q", command, shell)
			}
		}
	}
	for command, args := range r.GenerateMan {
		if _, ok := r.Commands[command]; !ok {
			return fmt.Errorf("generate-man.%s is not one of the Recipe's commands", command)
		}
		if len(args) == 0 {
			return fmt.Errorf("generate-man.%s has no arguments", command)
		}
	}
	return nil
}

// validateMan checks the patterns for man pages that the Recipe has under key.
func validateMan(key string, patterns []string) error {
	for _, pattern := range patterns {
		if _, err := path.Match(pattern, ""); err != nil {
			return fmt.Errorf("%s has an invalid pattern %q", key, pattern)
		}
		if !isWithinPackage(pattern) || !IsManPage(pattern) {
			return fmt.Errorf("%s must have paths within the Package that end in a section such as \".1\", got %q", key, pattern)
		}
	}
	return nil
}

func (r Recipe) validateUpstream() error {
	if r.Site != "" {
		if r.GitHub != (GitHub{}) {
			return errors.New("the Recipe has both site and github")
		}
		if !slices.Contains(sites, r.Site) {
			return fmt.Errorf("site must be one of %q, got %q", sites, r.Site)
		}
		return nil
	}
	if !repoPattern.MatchString(r.GitHub.Repo) {
		return fmt.Errorf("github.repo must look like \"owner/name\", got %q", r.GitHub.Repo)
	}
	if strings.Count(r.GitHub.Tag, VersionPlaceholder) != 1 {
		return fmt.Errorf("github.tag must contain %s once, got %q", VersionPlaceholder, r.GitHub.Tag)
	}
	return nil
}

func isWithinPackage(path string) bool {
	return filepath.IsLocal(path) && filepath.Clean(path) != "."
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// CheckName reports an error if name cannot be a Package's name. A valid one is
// safe to use as a file name.
func CheckName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("%q is not a valid Package name", name)
	}
	return nil
}

// Names lists the Packages that a Catalogue directory has Recipes for, in order.
func Names(catalogue string) ([]string, error) {
	entries, err := os.ReadDir(catalogue)
	if err != nil {
		return nil, fmt.Errorf("opening the Catalogue: %w", err)
	}
	var names []string
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".toml")
		if ok && CheckName(name) == nil {
			names = append(names, name)
		}
	}
	return names, nil
}

// Load reads the Recipe for the Package called name from a Catalogue directory. Its
// punch is as for Parse.
func Load(catalogue, name, punch string) (Recipe, error) {
	if err := CheckName(name); err != nil {
		return Recipe{}, err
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
	r, err := Parse(name, string(text), punch)
	if _, ok := errors.AsType[NeedsPunch](err); ok {
		return Recipe{}, err
	}
	if err != nil {
		return Recipe{}, fmt.Errorf("invalid Recipe %s: %w", path, err)
	}
	return r, nil
}
