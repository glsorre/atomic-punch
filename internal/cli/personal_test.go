package cli_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glsorre/atomic-punch/internal/githubtest"
)

// personalMachine has a Personal Catalogue besides the Shared Catalogue, which
// has a Recipe for "demo" only.
type personalMachine struct {
	*sharedMachine
	personal string // the directory with the Personal Catalogue's Recipes
}

func newPersonalMachine(t *testing.T, releases ...githubtest.Release) *personalMachine {
	t.Helper()
	m := &personalMachine{newSharedMachine(t, releases...), t.TempDir()}
	m.app.UserHome = filepath.Dir(m.app.Home)
	m.register(m.personal)
	return m
}

// register makes location the Personal Catalogue, and empties the Wanted List.
func (m *personalMachine) register(location string) {
	m.t.Helper()
	writeFile(m.t, m.wantedList(), "[catalogues]\npersonal = \""+location+"\"\n\n[packages]\n")
}

func (m *personalMachine) addPersonal(name, text string) {
	m.t.Helper()
	writeFile(m.t, filepath.Join(m.personal, name+".toml"), text)
}

// expectSaid checks that a message to the user mentions every one of the texts.
func expectSaid(t *testing.T, r result, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if !strings.Contains(r.stderr, text) {
			t.Errorf("said %q, want a mention of %q", r.stderr, text)
		}
	}
}

func TestPersonalPackageIsInstalledUpgradedAndFound(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	if r := m.mustPunch("install", "other"); strings.Contains(r.stderr, "Override") {
		t.Errorf("said %q, but nothing is overridden", r.stderr)
	}
	m.expectPrints("other", "other 1.0.0")

	// Straight from the Upstream: the job has not run since.
	m.github.SetReleases(withOther(demoRelease("2.0.0"), "other 2.0.0"), demoRelease("1.0.0"))
	m.mustPunch("upgrade")
	m.expectPrints("other", "other 2.0.0")

	if r := m.mustPunch("search", "oth"); strings.Join(strings.Fields(r.stdout), " ") != "other in the Personal Catalogue" {
		t.Errorf("printed %q", r.stdout)
	}
	m.mustPunch("install", "demo")
	m.expectDemoPrints("demo 1.0.0") // the shared Recipe, as last published
	m.expectFailure([]string{"install", "nosuch"}, `no Recipe for "nosuch"`, "Personal Catalogue")
}

func TestOverrideIsUsedInPlaceOfTheSharedRecipeWithANote(t *testing.T) {
	const note = "using the Override of demo"
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "override 1.0.0"))
	m.addPersonal("demo", otherRecipe)
	expectSaid(t, m.mustPunch("install", "demo"), note)
	m.expectDemoPrints("override 1.0.0")

	m.github.SetReleases(withOther(demoRelease("2.0.0"), "override 2.0.0"))
	expectSaid(t, m.mustPunch("upgrade"), note)
	m.expectDemoPrints("override 2.0.0")

	m.github.SetReleases(withOther(demoRelease("3.0.0"), "override 3.0.0"))
	r := m.mustPunch("sync", "--prune")
	if n := strings.Count(r.stderr, note); n != 1 {
		t.Errorf("sync mentioned the Override %d times, want once: %q", n, r.stderr)
	}
	m.expectDemoPrints("override 3.0.0")

	if r := m.mustPunch("search", "demo"); strings.Join(strings.Fields(r.stdout), " ") != "demo Override in the Personal Catalogue" {
		t.Errorf("printed %q", r.stdout)
	}
}

func TestPersonalCatalogueCanBeRelativeToTheHomeDirectory(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.register("~/my recipes")
	writeFile(t, filepath.Join(m.app.UserHome, "my recipes", "other.toml"), otherRecipe)
	m.mustPunch("install", "other")
	m.expectPrints("other", "other 1.0.0")
}

func TestUnusablePersonalCatalogueLeavesTheSharedOneWorking(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for name, tt := range map[string]struct{ list, reason string }{
		"missing path":  {"catalogues.personal = \"" + missing + "\"\n[packages]\n", missing},
		"relative path": {"catalogues.personal = \"recipes\"\n[packages]\n", "~/"},
		"not a string":  {"catalogues.personal = 1\n[packages]\n", "must be a string"},
		"mistyped":      {"[packages]\n[catalogues]\npersnal = \"/\"\n", "catalogues.persnal"},
		"not a table":   {"catalogues = 1\n[packages]\n", "must be a table"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newPersonalMachine(t, demoRelease("1.0.0"))
			writeFile(t, m.wantedList(), tt.list)
			expectSaid(t, m.mustPunch("install", "demo"), "catalogues.personal", m.wantedList(), tt.reason)
			m.expectDemoPrints("demo 1.0.0")
			m.mustPunch("upgrade")
			m.mustPunch("sync")
			m.mustPunch("search", "demo")
			m.expectFailure([]string{"install", "other"}, `no Recipe for "other"`, "catalogues.personal", tt.reason)
		})
	}
}

func TestPersonalPackagesAreNotPrunedWhileTheirCatalogueIsMissing(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.mustPunch("install", "other")
	if err := os.Rename(m.personal, m.personal+"-moved"); err != nil {
		t.Fatal(err)
	}
	m.expectFailure([]string{"sync", "--prune"}, "catalogues.personal", "other")
	m.expectPrints("other", "other 1.0.0")
}

func TestInvalidPersonalRecipeDoesNotBreakTheOthers(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	m.addPersonal("demo", "[github]\nrepo = 1\n")
	m.addPersonal("Capital", otherRecipe)
	expectSaid(t, m.mustPunch("install", "other"), "demo.toml", "Capital.toml")
	m.expectPrints("other", "other 1.0.0")

	// The user wants their own Recipe, so the shared one is no substitute.
	m.expectFailure([]string{"install", "demo"}, "demo.toml", "invalid")
	m.expectNoCommand("demo")
	if r := m.mustPunch("search", "demo"); !strings.Contains(r.stdout, "invalid Recipe in the Personal Catalogue") {
		t.Errorf("printed %q", r.stdout)
	}
}

// gitRepo makes a git repository of the directory with Recipes and returns its
// URL. commit records the directory as it now is.
func (m *personalMachine) gitRepo() (url string, commit func()) {
	m.t.Helper()
	// Neither the developer's own git settings nor their hooks matter here.
	m.t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	m.t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) {
		m.t.Helper()
		args = append([]string{"-C", m.personal, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			m.t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "--quiet")
	commit = func() {
		m.t.Helper()
		git("add", "--all")
		git("commit", "--quiet", "--allow-empty", "--message", "Recipes")
	}
	commit()
	return "file://" + m.personal, commit
}

// expectFound checks whether search finds the Package called name.
func (m *personalMachine) expectFound(want bool, name string, flags ...string) result {
	m.t.Helper()
	r := m.punch(append([]string{"search", name}, flags...)...)
	if got := strings.Contains(r.stdout, name); got != want {
		m.t.Errorf("search found %s: %v, want %v (it said %q)", name, got, want, r.stderr)
	}
	return r
}

func TestPersonalCatalogueAtAGitURLIsRefreshedHourly(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	url, commit := m.gitRepo()
	m.register(url)
	m.mustPunch("install", "other")
	m.expectPrints("other", "other 1.0.0")

	m.addPersonal("second", otherRecipe)
	commit()
	m.now = m.now.Add(59 * time.Minute)
	m.expectFound(false, "second")
	m.now = m.now.Add(2 * time.Minute)
	m.expectFound(true, "second")

	m.addPersonal("third", otherRecipe)
	commit()
	m.expectFound(false, "third")
	m.expectFound(true, "third", "--refresh")

	// Finding it unchanged is good for another hour.
	m.now = m.now.Add(61 * time.Minute)
	m.expectFound(true, "third")
	m.addPersonal("fourth", otherRecipe)
	commit()
	m.now = m.now.Add(59 * time.Minute)
	m.expectFound(false, "fourth")
}

func TestLocalCopyOfThePersonalCatalogueIsUsedWhenItsURLIsUnreachable(t *testing.T) {
	m := newPersonalMachine(t, withOther(demoRelease("1.0.0"), "other 1.0.0"))
	m.addPersonal("other", otherRecipe)
	url, _ := m.gitRepo()
	m.register(url)
	m.expectFound(true, "other")
	if err := os.Rename(m.personal, m.personal+"-moved"); err != nil {
		t.Fatal(err)
	}
	expectSaid(t, m.expectFound(true, "other", "--refresh"), "catalogues.personal", "using the local copy", "2026-12-26 12:00")

	// The copy is of that URL only.
	m.register(url + "-other")
	expectSaid(t, m.mustPunch("install", "demo"), "catalogues.personal", "no local copy")
	m.expectFound(false, "other")
}

func TestDamagedLocalCopyOfThePersonalCatalogueIsReplaced(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("1.0.0"))
	m.addPersonal("other", otherRecipe)
	url, _ := m.gitRepo()
	m.register(url)
	m.expectFound(true, "other")
	writeFile(t, filepath.Join(m.app.Home, "personal-catalogue.json"), "{")
	m.expectFound(true, "other")
}

// A git hook sets variables that point git to the repository it runs for.
func TestPersonalCatalogueIsFetchedFromWithinAGitHook(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("1.0.0"))
	m.addPersonal("other", otherRecipe)
	url, _ := m.gitRepo()
	m.register(url)
	unrelated := filepath.Join(t.TempDir(), "unrelated")
	t.Setenv("GIT_DIR", unrelated)
	t.Setenv("GIT_WORK_TREE", unrelated)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(unrelated, "index"))
	m.expectFound(true, "other")
	if _, err := os.Stat(unrelated); !os.IsNotExist(err) {
		t.Errorf("git touched the unrelated repository (err %v)", err)
	}
}

func TestMissingGitIsExplained(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("1.0.0"))
	m.register("https://example.com/recipes.git")
	t.Setenv("PATH", t.TempDir())
	expectSaid(t, m.mustPunch("search", "demo"), "catalogues.personal", "git")
}

func TestPersonalPackageWithNoPublishedChecksumMustMatchTheOneSeen(t *testing.T) {
	other := func(file githubtest.File) githubtest.Release {
		file.Name = "other-mac"
		return githubtest.Release{Tag: "v1.0.0", Files: []githubtest.File{file}}
	}
	m := newPersonalMachine(t, demoRelease("1.0.0"))
	m.addPersonal("other", otherRecipe)

	m.github.SetReleases(other(githubtest.File{Content: script("bad"), Digest: "sha256:" + strings.Repeat("0", 64)}))
	m.expectFailure([]string{"install", "other"}, "checksum mismatch")

	m.github.SetReleases(other(githubtest.File{Content: script("original"), NoDigest: true}))
	expectSaid(t, m.mustPunch("install", "other"), "Warning: ", "publishes no")
	m.expectPrints("other", "original")
	m.mustPunch("remove", "other")

	m.github.SetReleases(other(githubtest.File{Content: script("swapped"), NoDigest: true}))
	m.expectFailure([]string{"install", "other"}, "checksum mismatch", "recorded")
	m.expectNoCommand("other")
}

func TestChecksumsOfAnOverrideAndTheSharedPackageAreKeptApart(t *testing.T) {
	fork := githubtest.Release{Repo: "me/fork", Tag: "v1.0.0", Files: []githubtest.File{
		{Name: "demo-mac", Content: script("fork"), NoDigest: true},
	}}
	m := newPersonalMachine(t, demoRelease("1.0.0"), fork)
	m.mustPunch("install", "demo")
	m.addPersonal("demo", strings.Replace(demoRecipe, "acme/demo", "me/fork", 1))
	expectSaid(t, m.mustPunch("install", "demo"), "Override", "publishes no")
	m.expectDemoPrints("fork")

	os.Remove(filepath.Join(m.personal, "demo.toml"))
	m.mustPunch("install", "demo")
	m.expectDemoPrints("demo 1.0.0")
}

// forkRecipe is an Override of demo whose Upstream is a fork.
var forkRecipe = strings.Replace(demoRecipe, "acme/demo", "me/fork", 1)

func forkRelease(version string) githubtest.Release {
	r := demoRelease(version)
	r.Repo = "me/fork"
	r.Files[0].Content = script("fork " + version)
	return r
}

func TestOverriddenPackageStaysWhileThePersonalCatalogueIsMissing(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("2.0.0"), forkRelease("1.0.0"))
	m.addPersonal("demo", forkRecipe)
	m.mustPunch("install", "demo")
	if err := os.Rename(m.personal, m.personal+"-moved"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"upgrade"}, {"upgrade", "demo"}, {"sync"}, {"sync", "--prune"}} {
		m.expectFailure(args, "catalogues.personal", "demo", "installed from your Personal Catalogue")
		m.expectDemoPrints("fork 1.0.0")
	}
}

func TestAddingOrRemovingAnOverrideReplacesTheInstalledPackage(t *testing.T) {
	for _, track := range []string{"latest", "1", "1.0.0"} {
		for _, sharedVersion := range []string{"1.0.0", "1.0.1"} {
			if track == "1.0.0" && sharedVersion != track {
				continue
			}
			t.Run(track+" "+sharedVersion, func(t *testing.T) {
				m := newPersonalMachine(t, demoRelease(sharedVersion), forkRelease("1.0.0"))
				m.mustPunch("install", "demo@"+track)
				m.expectDemoPrints("demo " + sharedVersion)

				m.addPersonal("demo", forkRecipe)
				if r := m.mustPunch("upgrade"); !strings.Contains(r.stdout, "from your Personal Catalogue") {
					t.Errorf("printed %q", r.stdout)
				}
				m.expectDemoPrints("fork 1.0.0")
				if r := m.mustPunch("sync"); r.stdout != "demo 1.0.0 is up to date\n" {
					t.Errorf("the second time, printed %q", r.stdout)
				}

				os.Remove(filepath.Join(m.personal, "demo.toml"))
				if r := m.mustPunch("sync"); !strings.Contains(r.stdout, "from the Shared Catalogue") {
					t.Errorf("printed %q", r.stdout)
				}
				m.expectDemoPrints("demo " + sharedVersion)
			})
		}
	}
}

func TestRollbackFromAnOverrideLasts(t *testing.T) {
	m := newPersonalMachine(t, demoRelease("2.0.0"), forkRelease("1.0.0"), forkRelease("0.9.0"))
	m.mustPunch("install", "demo")
	m.addPersonal("demo", forkRecipe)
	m.mustPunch("upgrade")
	m.expectDemoPrints("fork 1.0.0")
	m.mustPunch("rollback", "demo")
	m.expectDemoPrints("demo 2.0.0")
	if r := m.mustPunch("upgrade"); !strings.Contains(r.stdout, "you rolled back from 1.0.0") {
		t.Errorf("printed %q", r.stdout)
	}
	m.expectDemoPrints("demo 2.0.0")

	m.github.SetReleases(demoRelease("2.0.0"), forkRelease("1.1.0"), forkRelease("1.0.0"))
	m.mustPunch("upgrade")
	m.expectDemoPrints("fork 1.1.0")
}

func TestOverrideWithTheSameUpstreamKeepsToTheRecordedChecksum(t *testing.T) {
	m := newPersonalMachine(t, demoReleases()...)
	m.setOldest(githubtest.File{Content: script("original"), NoDigest: true})
	m.mustPunch("install", "demo@3.0.0")
	m.mustPunch("remove", "demo")
	m.setOldest(githubtest.File{Content: script("swapped"), NoDigest: true})
	m.addPersonal("demo", demoRecipe)
	m.expectFailure([]string{"install", "demo@3.0.0"}, "checksum mismatch", "recorded")
	m.expectNothingActive()
}

func TestChecksumsOfPackagesFromOneRepositoryAreKeptApart(t *testing.T) {
	release := func(tag, prints string) githubtest.Release {
		return githubtest.Release{Tag: tag, Files: []githubtest.File{{Name: "tool", Content: script(prints), NoDigest: true}}}
	}
	m := newPersonalMachine(t, demoRelease("1.0.0"), release("a-v1.0.0", "a"), release("b-v1.0.0", "b"))
	for _, name := range []string{"a", "b"} {
		m.addPersonal(name, "[github]\nrepo = \"acme/demo\"\ntag = \""+name+"-v{version}\"\n[files]\nmacos-arm64 = \"tool\"\n")
		m.mustPunch("install", name)
		m.expectPrints(name, name)
	}
}

func TestChecksumRecordedByAnEarlierPunchStillCounts(t *testing.T) {
	m := newPersonalMachine(t, demoReleases()...)
	m.setOldest(githubtest.File{Content: script("swapped"), NoDigest: true})
	writeFile(t, filepath.Join(m.app.Home, "checksums.json"),
		`{"demo/3.0.0/demo-mac": {"sha256": "`+strings.Repeat("0", 64)+`", "published": false}}`)
	m.expectFailure([]string{"install", "demo@3.0.0"}, "checksum mismatch", "recorded")
}
