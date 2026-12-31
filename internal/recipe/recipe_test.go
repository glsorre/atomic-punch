package recipe_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/recipe"
)

func TestParseReadsUpstreamAndFilePerPlatform(t *testing.T) {
	got, err := recipe.Parse("jq", `
[github]
repo = "jqlang/jq"
tag = "jq-{version}"

[files]
macos-arm64 = "jq-macos-arm64"
linux-x86_64 = "jq-linux-amd64"
`, recipe.NoRelease)
	if err != nil {
		t.Fatal(err)
	}
	want := recipe.Recipe{
		Name:   "jq",
		GitHub: recipe.GitHub{Repo: "jqlang/jq", Tag: "jq-{version}"},
		Files: map[recipe.Platform]string{
			"macos-arm64":  "jq-macos-arm64",
			"linux-x86_64": "jq-linux-amd64",
		},
		Commands: map[string]string{"jq": "jq"}, // the default
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseReadsCommands(t *testing.T) {
	got, err := recipe.Parse("node", `
[github]
repo = "o/r"
tag = "v{version}"

[files]
linux-arm64 = "node-{version}.tar.gz"

[commands]
node = "bin/node"
npm = "bin/npm"
`, recipe.NoRelease)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"node": "bin/node", "npm": "bin/npm"}; !reflect.DeepEqual(got.Commands, want) {
		t.Errorf("got commands %v, want %v", got.Commands, want)
	}
}

func TestParseReadsAnUpstreamWithItsOwnSite(t *testing.T) {
	got, err := recipe.Parse("node", `
site = "nodejs.org"
npm = "lib/node_modules/npm"

[files]
linux-arm64 = "node-v{version}-linux-arm64.tar.gz"
`, recipe.NoRelease)
	if err != nil {
		t.Fatal(err)
	}
	if got.Site != recipe.NodeSite || got.NPM != "lib/node_modules/npm" {
		t.Errorf("got site %q and npm %q", got.Site, got.NPM)
	}
}

func TestParseRejectsInvalidRecipes(t *testing.T) {
	const github = "[github]\nrepo = \"o/r\"\ntag = \"v{version}\"\n"
	const files = "[files]\nlinux-arm64 = \"f\"\n"
	tests := map[string]struct{ text, wantErr string }{
		"malformed TOML":               {"[github", "toml"},
		"minimum of two numbers":       {"minimum-punch = \"0.5\"\n" + github + files, "minimum-punch"},
		"minimum with a v":             {"minimum-punch = \"v0.5.0\"\n" + github + files, "v0.5.0"},
		"minimum with leading zeros":   {"minimum-punch = \"0.05.0\"\n" + github + files, "0.05.0"},
		"empty minimum":                {"minimum-punch = \"\"\n" + github + files, "minimum-punch"},
		"capitalized minimum":          {"Minimum-Punch = \"x\"\n" + github + files, "minimum-punch"},
		"minimum that is no string":    {"minimum-punch = 1\n" + github + files, "minimum-punch"},
		"minimum without the key":      {"minimum-punch = \"0.3.9\"\n" + github + files, "at least 0.4.0"},
		"minimum and a misspelt key":   {"minimum-punch = \"0.4.0\"\nsitee = 1\n" + github + files, "sitee"},
		"misspelt key":                 {github + "tagg = \"x\"\n" + files, "github.tagg"},
		"missing repo":                 {"[github]\ntag = \"v{version}\"\n" + files, "github.repo"},
		"repo without an owner":        {"[github]\nrepo = \"r\"\ntag = \"v{version}\"\n" + files, "github.repo"},
		"tag without its placeholder":  {"[github]\nrepo = \"o/r\"\ntag = \"stable\"\n" + files, "{version}"},
		"unknown site":                 {"site = \"example.com\"\n" + files, "example.com"},
		"both a site and GitHub":       {"site = \"go.dev\"\n" + github + files, "both"},
		"npm outside the Package":      {"npm = \"../npm\"\n" + github + files, "../npm"},
		"malformed file pattern":       {"site = \"adoptium.net\"\n[files]\nlinux-arm64 = \"[a\"\n", "[a"},
		"malformed Python file":        {"site = \"github.com/astral-sh/python-build-standalone\"\n[files]\nlinux-arm64 = \"[a\"\n", "[a"},
		"no files":                     {github, "files"},
		"unsupported platform":         {github + "[files]\nwindows-arm64 = \"f\"\n", "windows-arm64"},
		"empty file name":              {github + "[files]\nlinux-arm64 = \"\"\n", "linux-arm64"},
		"root for no file":             {github + files + "[roots]\nmacos-arm64 = \"x\"\n", "roots.macos-arm64"},
		"root outside the Package":     {github + files + "[roots]\nlinux-arm64 = \"../x\"\n", "../x"},
		"merge outside the Package":    {"merge = [\"../x\"]\n" + github + files, "../x"},
		"malformed merge pattern":      {"merge = [\"[a\"]\n" + github + files, "[a"},
		"command with a slash":         {github + files + "[commands]\n\"../x\" = \"x\"\n", "../x"},
		"command outside the Package":  {github + files + "[commands]\nx = \"../x\"\n", "commands.x"},
		"command that is the Package":  {github + files + "[commands]\nx = \".\"\n", "commands.x"},
		"command with no path":         {github + files + "[commands]\nx = \"\"\n", "commands.x"},
		"platform's path for no file":  {github + files + "[platform-commands.macos-arm64]\ndemo = \"x\"\n", "platform-commands.macos-arm64"},
		"platform's own command":       {github + files + "[platform-commands.linux-arm64]\nx = \"x\"\n", "platform-commands.linux-arm64.x"},
		"platform's path outside":      {github + files + "[platform-commands.linux-arm64]\ndemo = \"../x\"\n", "../x"},
		"man page outside the Package": {"man = [\"../x.1\"]\n" + github + files, "../x.1"},
		"man page without a section":   {"man = [\"doc/*\"]\n" + github + files, "doc/*"},
		"malformed man pattern":        {"man = [\"[a.1\"]\n" + github + files, "[a.1"},
		"completions for no command":   {github + files + "[completions.x]\nzsh = \"x\"\n", "completions.x"},
		"completions for no shell":     {github + files + "[completions.demo]\ntcsh = \"x\"\n", "tcsh"},
		"completions outside":          {github + files + "[completions.demo]\nzsh = \"../x\"\n", "completions.demo.zsh"},
		"running another program":      {github + files + "[generate-completions]\ncurl = [\"{shell}\"]\n", "generate-completions.curl"},
		"running a program by path":    {github + files + "[generate-completions]\n\"/bin/sh\" = [\"{shell}\"]\n", "/bin/sh"},
		"generating for no shell":      {github + files + "[generate-completions]\ndemo = [\"completion\"]\n", "{shell}"},
		"extra file outside":           {github + files + "[extra-files]\n\"../x\" = \"f\"\n", "../x"},
		"extra file without a name":    {github + files + "[extra-files]\nx = \"\"\n", "extra-files"},
		"extra file of a site":         {"site = \"go.dev\"\n" + files + "[extra-files]\nx = \"f\"\n", "extra-files"},
		"man pages for no file":        {github + files + "[platform-man]\nmacos-arm64 = [\"x.1\"]\n", "platform-man.macos-arm64"},
		"platform's page outside":      {github + files + "[platform-man]\nlinux-arm64 = [\"../x.1\"]\n", "../x.1"},
		"shells for nothing generated": {github + files + "[completion-shells]\ndemo = [\"zsh\"]\n", "completion-shells.demo"},
		"generating for unknown shell": {github + files + "[generate-completions]\ndemo = [\"{shell}\"]\n[completion-shells]\ndemo = [\"tcsh\"]\n", "tcsh"},
		"generating for an empty list": {github + files + "[generate-completions]\ndemo = [\"{shell}\"]\n[completion-shells]\ndemo = []\n", "completion-shells.demo"},
		"man pages by another program": {github + files + "[generate-man]\ncurl = [\"--man\"]\n", "generate-man.curl"},
		"man pages by no arguments":    {github + files + "[generate-man]\ndemo = []\n", "generate-man.demo"},
		"bundled and generated": {github + files + "[completions.demo]\nzsh = \"x\"\n[generate-completions]\ndemo = [\"{shell}\"]\n",
			"both"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := recipe.Parse("demo", tt.text, "")
			if err == nil {
				t.Fatal("got no error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not mention %q", err, tt.wantErr)
			}
		})
	}
}

// CI runs this on every supported platform.
func TestShippedRecipesCoverThisPlatform(t *testing.T) {
	paths, err := filepath.Glob("../../catalogue/*.toml")
	if err != nil || len(paths) == 0 {
		t.Fatalf("found no Recipes (err %v)", err)
	}
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".toml")
		r, err := recipe.Load("../../catalogue", name, "")
		if err != nil {
			t.Error(err)
			continue
		}
		if platform := recipe.CurrentPlatform(); r.Files[platform] == "" {
			t.Errorf("the %s Recipe has no file for %s", name, platform)
		}
	}
}

// The README lists the tools by hand, in groups, with a link and a description for each.
// The published descriptions are those, without the Markdown.
func TestReadmeAndDescriptionsCoverEveryRecipe(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile("../../catalogue/descriptions.json")
	if err != nil {
		t.Fatal(err)
	}
	var descriptions map[string]string
	if err := json.Unmarshal(text, &descriptions); err != nil {
		t.Fatal(err)
	}
	names, err := recipe.Names("../../catalogue")
	if err != nil {
		t.Fatal(err)
	}
	if described := slices.Sorted(maps.Keys(descriptions)); !slices.Equal(described, names) {
		t.Errorf("descriptions.json describes %v, want each Recipe in catalogue: %v", described, names)
	}
	for name, description := range descriptions {
		if strings.TrimSpace(description) == "" {
			t.Errorf("the description of %s is empty", name)
		}
	}
	var listed []string
	for _, row := range regexp.MustCompile("(?m)^\\| \\[`(.+?)`\\]\\(.+?\\) \\| (.+) \\|$").FindAllStringSubmatch(string(readme), -1) {
		name, description := row[1], strings.ReplaceAll(row[2], "`", "")
		listed = append(listed, name)
		if descriptions[name] != description {
			t.Errorf("descriptions.json says of %s %q, but the README %q", name, descriptions[name], description)
		}
	}
	slices.Sort(listed)
	names = slices.DeleteFunc(names, func(name string) bool { return name == "punch" }) // the reader has it already
	if !slices.Equal(listed, names) {
		t.Errorf("the README's tables list %v, want each Recipe in catalogue once: %v", listed, names)
	}
}

func TestParseTellsWhichPunchTheRecipeNeeds(t *testing.T) {
	const minimum = "minimum-punch = \"0.10.0\"\n"
	const usable = "[github]\nrepo = \"o/r\"\ntag = \"v{version}\"\n[files]\nlinux-arm64 = \"f\"\n"
	for name, text := range map[string]string{
		"otherwise usable":   minimum + usable,
		"unknown key":        minimum + "new = 1\n" + usable,
		"new type for a key": minimum + "files = 1\n",
		"unknown site":       minimum + "site = \"example.com\"\n",
	} {
		_, err := recipe.Parse("demo", text, "0.9.1")
		if want := (recipe.NeedsPunch{Minimum: "0.10.0", Running: "0.9.1"}); err != want {
			t.Errorf("%s: got error %v, want %v", name, err, want)
		}
	}
	for _, punch := range []string{"0.10.0", "0.10.1", "1.0.0", "dev", ""} {
		r, err := recipe.Parse("demo", minimum+usable, punch)
		if err != nil || r.MinimumPunch != "0.10.0" {
			t.Errorf("punch %q: got minimum %q and error %v", punch, r.MinimumPunch, err)
		}
	}
}

// Otherwise a punch that is too old would tell the user to upgrade punch, and fail to.
func TestPunchItselfNeedsNoMinimum(t *testing.T) {
	r, err := recipe.Load("../../catalogue", "punch", "")
	if err != nil {
		t.Fatal(err)
	}
	if r.MinimumPunch != "" {
		t.Errorf("the Recipe for punch needs punch %s, so an older one could not upgrade itself", r.MinimumPunch)
	}
}
