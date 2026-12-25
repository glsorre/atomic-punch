package recipe_test

import (
	"reflect"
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
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseRejectsInvalidRecipes(t *testing.T) {
	const github = "[github]\nrepo = \"o/r\"\ntag = \"v{version}\"\n"
	const files = "[files]\nlinux-arm64 = \"f\"\n"
	tests := map[string]struct{ text, wantErr string }{
		"malformed TOML":              {"[github", "toml"},
		"misspelt key":                {github + "tagg = \"x\"\n" + files, "github.tagg"},
		"missing repo":                {"[github]\ntag = \"v{version}\"\n" + files, "github.repo"},
		"repo without an owner":       {"[github]\nrepo = \"r\"\ntag = \"v{version}\"\n" + files, "github.repo"},
		"tag without its placeholder": {"[github]\nrepo = \"o/r\"\ntag = \"stable\"\n" + files, "{version}"},
		"no files":                    {github, "files"},
		"unsupported platform":        {github + "[files]\nwindows-arm64 = \"f\"\n", "windows-arm64"},
		"empty file name":             {github + "[files]\nlinux-arm64 = \"\"\n", "linux-arm64"},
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
func TestShippedJqRecipeCoversThisPlatform(t *testing.T) {
	r, err := recipe.Load("../../catalogue", "jq")
	if err != nil {
		t.Fatal(err)
	}
	if platform := recipe.CurrentPlatform(); r.Files[platform] == "" {
		t.Errorf("the jq Recipe has no file for %s", platform)
	}
}
