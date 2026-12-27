package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/githubtest"
	"github.com/glsorre/atomic-punch/internal/recipe"
)

// expectJSON runs punch with --json and checks its exit code and that it prints
// just the document want, in which the order of fields does not matter.
func (m *machine) expectJSON(code int, want string, args ...string) result {
	m.t.Helper()
	r := m.punch(append(args, "--json")...)
	if r.code != code {
		m.t.Errorf("punch %v exited with %d, want %d: %s", args, r.code, code, r.stderr)
	}
	var got, wanted any
	if err := json.Unmarshal([]byte(want), &wanted); err != nil {
		m.t.Fatalf("the test's own JSON: %v", err)
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		m.t.Fatalf("punch %v printed %q: %v", args, r.stdout, err)
	}
	if !reflect.DeepEqual(got, wanted) {
		m.t.Errorf("punch %v printed\n%s\nwant\n%s", args, r.stdout, want)
	}
	return r
}

func TestListAsJSONHasTracks(t *testing.T) {
	m := newMachine(t)
	if r := m.punch("list", "--json"); r.stdout != "[]\n" || r.stderr != "" || r.code != 0 {
		t.Errorf("with nothing installed, got %+v", r)
	}
	m.publish(demoRelease("1.2.0"))
	for argument, track := range map[string]string{"demo": "latest", "demo@1": "1", "demo@1.2.0": "1.2.0"} {
		m.mustPunch("install", argument)
		r := m.expectJSON(0, `[{"name": "demo", "version": "1.2.0", "track": "`+track+`"}]`, "list")
		if r.stderr != "" {
			t.Errorf("said %q", r.stderr)
		}
	}
	for list, reason := range map[string]string{
		"[packages]\n":               "not on the Wanted List",
		"[packages]\ndemo = \"x\"\n": "is not a version",
	} {
		writeFile(t, m.wantedList(), list)
		r := m.expectJSON(0, `[{"name": "demo", "version": "1.2.0", "track": null}]`, "list")
		expectSaid(t, r, "Warning: ", reason)
		if r := m.mustPunch("list"); r.stdout != "demo  1.2.0\n" || r.stderr != "" {
			t.Errorf("without the flag, printed %q and said %q", r.stdout, r.stderr)
		}
	}
}

func TestSearchAsJSON(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("2.0.0"), demoRelease("1.0.0"))
	m.app.Version = "0.4.0"
	m.describe(map[string]string{"demo": "Show <how> it works"})
	const shared = `{"name": "demo", "description": "Show <how> it works", "newestVersion": "2.0.0",
		"catalogue": "shared", "isOverride": false, "problem": null}`
	if r := m.expectJSON(0, "["+shared+"]", "search", "demo"); !strings.Contains(r.stdout, "<how>") {
		t.Errorf("printed %q, which is hard to read", r.stdout)
	}
	expectSaid(t, m.expectJSON(1, `[]`, "search", "nosuch"), `no Package matches "nosuch"`)

	m.addPersonal("demo", otherRecipe)
	m.addPersonal("demo-new", tooNewRecipe)
	m.addPersonal("demo-bad", "[github")
	r := m.punch("search", "--json", "demo")
	var found []map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &found); err != nil || len(found) != 3 {
		t.Fatalf("printed %q: %v", r.stdout, err)
	}
	for i, want := range []struct {
		name       string
		isOverride bool
		problem    string
	}{{"demo", true, ""}, {"demo-bad", false, "is invalid"}, {"demo-new", false, needsPunch}} {
		f := found[i]
		problem, _ := f["problem"].(string)
		if f["name"] != want.name || f["isOverride"] != want.isOverride || f["catalogue"] != "personal" || f["newestVersion"] != nil ||
			(problem == "") != (want.problem == "") || !strings.Contains(problem, want.problem) {
			t.Errorf("got %v, want %+v", f, want)
		}
	}
}

func TestSearchAsJSONSaysIfThereIsNoBuildForThisPlatform(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.app.Platform = recipe.LinuxARM64
	m.expectJSON(0, `[{"name": "demo", "description": null, "newestVersion": "1.0.0", "catalogue": "shared",
		"isOverride": false, "problem": "demo 1.0.0 has no build for linux-arm64"}]`, "search", "demo")
}

func TestSearchAsJSONInACatalogueDirectory(t *testing.T) {
	m := newMachine(t)
	m.expectJSON(0, `[{"name": "demo", "description": null, "newestVersion": null, "catalogue": null,
		"isOverride": false, "problem": null}]`, "search", "demo")
}

func TestOutdatedAsJSON(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("1.0.0"), forkRelease("1.0.0"))
	expectSaid(t, m.expectJSON(0, `[]`, "outdated"), "Nothing is installed")
	m.mustPunch("install", "demo@1")
	expectSaid(t, m.expectJSON(0, `[]`, "outdated"), "Nothing to upgrade")

	m.release(demoRelease("2.0.0"), demoRelease("1.1.0"), demoRelease("1.0.0"), forkRelease("1.0.0"))
	m.expectJSON(0, `[{"name": "demo", "version": "1.0.0", "newVersion": "1.1.0", "track": "1",
		"catalogue": "shared", "hasMoved": false}]`, "outdated", "--refresh")
	m.addPersonal("demo", forkRecipe)
	m.expectJSON(0, `[{"name": "demo", "version": "1.0.0", "newVersion": "1.0.0", "track": "1",
		"catalogue": "personal", "hasMoved": true}]`, "outdated")
}

func TestOutdatedAsJSONLeavesOutWhatItCannotCheck(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("other", otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")
	m.publish(withOther(demoRelease("2.0.0"), "other 2.0.0"))
	m.addRecipe("demo", "[github")
	r := m.expectJSON(1, `[{"name": "other", "version": "1.0.0", "newVersion": "2.0.0", "track": "latest",
		"catalogue": null, "hasMoved": false}]`, "outdated")
	expectSaid(t, r, "cannot upgrade demo", "could not check 1 of 2 Packages")
	m.addRecipe("other", "[github")
	m.expectJSON(1, `[]`, "outdated")
}

func TestOutdatedAsJSONLeavesOutAVersionWithNoBuildForThisPlatform(t *testing.T) {
	m := newMachine(t)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.publish(demoRelease("1.0.0"), githubtest.Release{Tag: "v2.0.0", Files: []githubtest.File{{Name: "demo-linux", Content: "linux"}}})
	expectSaid(t, m.expectJSON(0, `[]`, "outdated"), "2.0.0 has no build")
	info := m.expectInfoJSON("demo", map[string]any{"isOutdated": false, "newVersion": nil, "newestVersion": "2.0.0"})
	if notes := info["notes"].([]any); len(notes) != 1 || !strings.Contains(notes[0].(string), "2.0.0 has no build") {
		t.Errorf("noted %q", notes)
	}
}

// expectInfoJSON checks some of the fields that punch info has for a Package, and
// returns all.
func (m *machine) expectInfoJSON(name string, want map[string]any) map[string]any {
	m.t.Helper()
	r := m.mustPunch("info", name, "--json")
	var info map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &info); err != nil {
		m.t.Fatalf("printed %q: %v", r.stdout, err)
	}
	for field, value := range want {
		if got, ok := info[field]; !ok || !reflect.DeepEqual(got, value) {
			m.t.Errorf("%s is %v, want %v", field, got, value)
		}
	}
	return info
}

func TestInfoAsJSON(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.describe(map[string]string{"demo": "Show how it works"})
	m.expectJSON(0, `{"name": "demo", "description": "Show how it works", "upstream": "github.com/acme/demo",
		"catalogue": "shared", "isOverride": false, "newestVersion": "1.0.0", "commands": ["demo"],
		"version": null, "isWanted": false, "track": null, "hasMoved": false, "previousVersion": null,
		"skippedVersion": null, "isOutdated": null, "newVersion": null, "notes": []}`, "info", "demo")

	m.mustPunch("install", "demo@1")
	m.release(demoRelease("1.1.0"), demoRelease("1.0.0"))
	m.mustPunch("upgrade", "--refresh")
	m.expectInfoJSON("demo", map[string]any{"isOutdated": false, "newVersion": nil, "previousVersion": "1.0.0"})
	m.release(demoRelease("2.0.0"), demoRelease("1.2.0"), demoRelease("1.1.0"), demoRelease("1.0.0"))
	m.now = m.now.Add(2 * time.Hour)
	m.mustPunch("rollback", "demo")
	m.expectInfoJSON("demo", map[string]any{"version": "1.0.0", "isWanted": true, "track": "1", "newestVersion": "2.0.0",
		"isOutdated": true, "newVersion": "1.2.0", "previousVersion": nil, "skippedVersion": "1.1.0"})
}

func TestInfoAsJSONOnAWantedPackageThatIsNotInstalled(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	writeFile(t, m.wantedList(), "[packages]\ndemo = \"1\"\n")
	m.expectInfoJSON("demo", map[string]any{"version": nil, "isWanted": true, "track": "1", "isOutdated": nil})
}

func TestInfoAsJSONOnAnOverride(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("1.0.0"), forkRelease("1.0.0"))
	m.mustPunch("install", "demo")
	m.addPersonal("demo", forkRecipe)
	m.expectInfoJSON("demo", map[string]any{"catalogue": "personal", "isOverride": true, "hasMoved": true,
		"isOutdated": true, "newVersion": "1.0.0"})
}

func TestInfoAsJSONSaysWhatIsNotKnown(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	if err := os.RemoveAll(filepath.Join(m.app.Home, "packages", "demo", "1.0.0", ".punch")); err != nil {
		t.Fatal(err)
	}
	m.expectInfoJSON("demo", map[string]any{"commands": nil, "version": "1.0.0"})

	// Without a Catalogue, only what is on disk is known.
	if err := os.Remove(filepath.Join(m.app.Home, "shared-catalogue.json")); err != nil {
		t.Fatal(err)
	}
	m.app.SharedCatalogueURL = unreachable
	info := m.expectInfoJSON("demo", map[string]any{"catalogue": nil, "newestVersion": nil, "isOutdated": nil, "newVersion": nil})
	if len(info["notes"].([]any)) == 0 {
		t.Error("the notes do not say why")
	}
}

func TestNoJSONWithoutAResult(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.app.SharedCatalogueURL = unreachable
	for code, commands := range map[int][][]string{
		1: {{"search", "demo", "--json"}, {"info", "demo", "--json"}, {"info", "../demo", "--json"}},
		2: {{"--json"}, {"search", "--json"}, {"info", "--json"}, {"list", "demo", "--json"},
			{"install", "--json"}, {"upgrade", "--json"}, {"sync", "--json"}},
	} {
		for _, args := range commands {
			if r := m.punch(args...); r.code != code || r.stdout != "" || r.stderr == "" {
				t.Errorf("punch %v: got %+v, want only a message and code %d", args, r, code)
			}
		}
	}
	if r := m.mustPunch("help"); !strings.Contains(r.stdout, "--json") {
		t.Error("the help does not include --json")
	}
}
