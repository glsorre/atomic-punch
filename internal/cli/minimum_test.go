package cli_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/catalogue"
)

// tooNewRecipe also has a key that this punch does not know.
const tooNewRecipe = "minimum-punch = \"0.5.0\"\nnew-key = 1\n" + otherRecipe

const needsPunch = "its Recipe needs punch 0.5.0 or later, and this is 0.4.0. Run punch upgrade punch, then try again"

// expectSearch checks what search tells of the only Package that matches name.
func (m *machine) expectSearch(name, want string) {
	m.t.Helper()
	if got := strings.Join(strings.Fields(m.mustPunch("search", name).stdout), " "); got != name+" "+want {
		m.t.Errorf("search printed %q, want %q", got, name+" "+want)
	}
}

func TestSharedRecipeThatNeedsANewerPunchSaysSo(t *testing.T) {
	m := newSharedMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.app.Version = "0.4.0"
	writeFile(t, filepath.Join(m.recipes, "other.toml"), otherRecipe)
	m.runJob()
	m.mustPunch("install", "demo")
	m.mustPunch("install", "other")

	m.release(withOther(demoRelease("2.0.0"), "other 2.0.0"))
	m.editPublished("other", "minimum-punch = \"0.5.0\"\nnew-key = 1\n")
	r := m.punch("upgrade", "--refresh")
	if r.code != 1 || r.stdout != "Upgraded demo from 1.0.0 to 2.0.0\n" {
		t.Errorf("exited with %d and printed %q", r.code, r.stdout)
	}
	expectSaid(t, r, "punch: cannot upgrade other: "+needsPunch+"\n", "1 of 2 Packages")
	m.expectPrints("other", "other 1.0.0")
	m.expectFailure([]string{"install", "other"}, "punch: cannot install other: "+needsPunch+"\n")
	m.expectSearch("other", "needs punch 0.5.0 or later")
	m.expectSearch("demo", "2.0.0")
}

func TestPersonalRecipeThatNeedsANewerPunchIsNotInvalid(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.app.Version = "0.4.0"
	m.addPersonal("other", tooNewRecipe)
	if r := m.mustPunch("install", "demo"); strings.Contains(r.stderr, "other") {
		t.Errorf("said %q, but other was not asked for", r.stderr)
	}
	m.expectFailure([]string{"install", "other"}, "cannot install other: "+needsPunch)
	m.expectSearch("other", "needs punch 0.5.0 or later")

	// The user wants their own Recipe, so the shared one is no substitute.
	m.addPersonal("demo", tooNewRecipe)
	m.expectFailure([]string{"install", "demo"}, "cannot install demo: "+needsPunch)
	m.expectFailure([]string{"upgrade", "demo"}, "cannot upgrade demo: "+needsPunch)
	m.expectSearch("demo", "needs punch 0.5.0 or later")
}

func TestDevelopmentBuildIsNeverTooOld(t *testing.T) {
	m := newMachine(t)
	m.app.Version = "dev"
	m.addRecipe("other", "minimum-punch = \"0.5.0\"\n"+otherRecipe)
	m.publish(withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.mustPunch("install", "other")
	m.expectPrints("other", "other 1.0.0")
}

func TestNothingIsPrunedIfAWantedRecipeNeedsANewerPunch(t *testing.T) {
	m := newMachine(t)
	m.app.Version = "0.4.0"
	m.addRecipe("other", tooNewRecipe)
	m.publish(demoRelease("1.0.0"))
	m.mustPunch("install", "demo")
	writeFile(t, m.wantedList(), "[packages]\nother = \"latest\"\n")
	m.expectFailure([]string{"sync", "--prune"}, "cannot install other: "+needsPunch, "on the Wanted List can be installed: other: "+needsPunch)
	m.expectDemoPrints("demo 1.0.0")
}

// editPublished puts text at the start of a published Recipe, as if a job with newer
// code had published it.
func (m *sharedMachine) editPublished(name, text string) {
	m.t.Helper()
	path := filepath.Join(m.published, "catalogue.json")
	var shared catalogue.Shared
	if err := json.Unmarshal([]byte(readFile(m.t, path)), &shared); err != nil {
		m.t.Fatal(err)
	}
	p := shared.Packages[name]
	p.Recipe = text + p.Recipe
	shared.Packages[name] = p
	edited, err := json.Marshal(shared)
	if err != nil {
		m.t.Fatal(err)
	}
	writeFile(m.t, path, string(edited))
}

func TestUnknownKeyWithoutAMinimumIsStillAnError(t *testing.T) {
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.app.Version = "0.4.0"
	m.editPublished("demo", "new-key = 1\n")
	m.expectFailure([]string{"install", "demo"}, "does not understand the Recipe for demo", "new-key")

	m.editPublished("demo", "minimum-punch = \"0.4.0\"\n") // which this punch meets
	m.expectFailure([]string{"install", "demo", "--refresh"}, "does not understand the Recipe for demo", "new-key")
	m.expectNothingActive()
}

func TestViewSaysWhichPunchARecipeNeeds(t *testing.T) {
	t.Parallel()
	m := newSharedMachine(t, demoRelease("1.0.0"))
	m.app.Version = "0.4.0"
	m.mustPunch("install", "demo")
	m.editPublished("demo", "minimum-punch = \"0.5.0\"\nnew-key = 1\n")
	m.now = m.now.Add(2 * time.Hour)
	v := m.view()
	v.waitForLine("demo 1.0.0 latest cannot check")
	v.WaitForText("needs punch 0.5.0 or later, and this is 0.4.0")
	v.Press("/")
	v.waitForLine("demo needs punch 0.5.0 or later installed 1.0.0")
}
