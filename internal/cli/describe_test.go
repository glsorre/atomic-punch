package cli_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/recipe"
)

// describe publishes these descriptions, by Package name, and a Recipe for each.
func (m *sharedMachine) describe(descriptions map[string]string) {
	m.t.Helper()
	for name := range descriptions {
		if name != "demo" {
			writeFile(m.t, filepath.Join(m.recipes, name+".toml"), otherRecipe)
		}
	}
	text, err := json.Marshal(descriptions)
	if err != nil {
		m.t.Fatal(err)
	}
	writeFile(m.t, filepath.Join(m.recipes, "descriptions.json"), string(text))
	m.runJob()
}

// newDescribedMachine has a Shared Catalogue of Packages with descriptions, chosen to
// show what a search text matches.
func newDescribedMachine(t *testing.T) *personalMachine {
	t.Helper()
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.describe(map[string]string{
		"demo":     "Query and transform JSON",
		"jsonnet":  "A language for data",
		"sandbox":  "Run untrusted code",
		"compiler": "Compile C++ and .NET",
	})
	return m
}

func TestSearchMatchesNamesAndDescriptions(t *testing.T) {
	m := newDescribedMachine(t)
	for text, want := range map[string]string{
		"json":           "jsonnet demo", // by name first
		"JSON":           "jsonnet demo",
		"json query":     "demo",
		"dem trans":      "demo", // one in the name, one in the description
		"trust":          "",     // only within a word
		"untrust":        "sandbox",
		"box":            "sandbox", // a name matches anywhere
		"c++":            "compiler",
		".net":           "compiler",
		"net":            "jsonnet compiler",
		"json untrusted": "",
		"":               "compiler demo jsonnet sandbox",
	} {
		r := m.punch("search", text)
		var names []string
		for line := range strings.Lines(r.stdout) {
			names = append(names, strings.Fields(line)[0])
		}
		if got := strings.Join(names, " "); got != want {
			t.Errorf("punch search %q found %q, want %q", text, got, want)
		}
	}
	if r := m.mustPunch("search", "json", "query"); !strings.HasPrefix(r.stdout, "demo ") {
		t.Errorf("with two arguments, search printed %q", r.stdout)
	}
	m.expectFailure([]string{"search", "json", "nosuch"}, `no Package matches "json nosuch"`)
}

func TestSearchShowsDescriptionsInAColumn(t *testing.T) {
	m := newDescribedMachine(t)
	m.addPersonal("mine", otherRecipe)
	m.addPersonal("demo", demoRecipe) // the Override is of the same Package
	want := `compiler  1.0.0                               Compile C++ and .NET
demo      Override in the Personal Catalogue  Query and transform JSON
jsonnet   1.0.0                               A language for data
mine      in the Personal Catalogue
sandbox   1.0.0                               Run untrusted code
`
	if got := m.mustPunch("search", "").stdout; got != want {
		t.Errorf("printed\n%s\nwant\n%s", got, want)
	}
	m.addPersonal("demo", "invalid")
	m.expectSearch("demo", "invalid Recipe in the Personal Catalogue Query and transform JSON")
	m.app.Platform = recipe.LinuxARM64
	m.expectSearch("jsonnet", "1.0.0 has no build for linux-arm64 A language for data")
}

func TestViewShowsAndSearchesDescriptions(t *testing.T) {
	t.Parallel()
	m := newDescribedMachine(t)
	m.addPersonal("mine", otherRecipe)
	m.mustPunch("install", "demo")
	v := m.view()
	v.WaitForText("Query and transform JSON") // below the list
	v.waitForLine("demo 1.0.0 latest")

	v.Press("/")
	v.WaitForText("Description")
	v.waitForLine("mine in the Personal Catalogue")
	v.waitForLine("sandbox 1.0.0 Run untrusted code")
	v.Press("json")
	v.waitForLine("demo 1.0.0 installed 1.0.0 Query and transform JSON")
	v.WaitForText("> jsonnet")
	v.WaitForNoText("sandbox")
	v.Press(" query")
	v.WaitForText("> demo")
	v.WaitForNoText("jsonnet")
	if n := strings.Count(v.Text(), "Query and transform JSON"); n != 1 {
		t.Errorf("the description is shown %d times, want once, since its row has room:\n%s", n, v.Text())
	}
}

func TestViewShowsTheWholeDescriptionOfTheSelectedRowIfItIsCut(t *testing.T) {
	t.Parallel()
	m := newDescribedMachine(t)
	v := m.open(t.Context(), 40, 24)
	v.Press("/compiler")
	v.WaitForText("…")
	v.waitForLine("Compile C++ and .NET")
}
