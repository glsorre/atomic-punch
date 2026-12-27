package recipe_test

import (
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
`)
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
`)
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
`)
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
			_, err := recipe.Parse("demo", tt.text)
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
		r, err := recipe.Load("../../catalogue", name)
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
func TestReadmeListsEveryRecipe(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, row := range regexp.MustCompile("(?m)^\\| \\[`(.+?)`\\]").FindAllStringSubmatch(string(readme), -1) {
		listed = append(listed, row[1])
	}
	slices.Sort(listed)
	names, err := recipe.Names("../../catalogue")
	if err != nil {
		t.Fatal(err)
	}
	names = slices.DeleteFunc(names, func(name string) bool { return name == "punch" }) // the reader has it already
	if !slices.Equal(listed, names) {
		t.Errorf("the README's tables list %v, want each Recipe in catalogue once: %v", listed, names)
	}
}
