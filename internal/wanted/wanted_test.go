package wanted_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/wanted"
)

func listWith(t *testing.T, text string) wanted.List {
	t.Helper()
	path := filepath.Join(t.TempDir(), "punch.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return wanted.List{Path: path}
}

func expectText(t *testing.T, l wanted.List, want string) {
	t.Helper()
	got, err := os.ReadFile(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func commit(t *testing.T, change *wanted.Change, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if err := change.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestTracksWithPrereleases(t *testing.T) {
	for text, want := range map[string]struct {
		isExact            bool
		includes, excludes string
	}{
		"latest":       {false, "1.0.0-rc.1", ""},
		"1":            {false, "1.0.0-rc.1", "10.0.0-rc.1"},
		"1.0":          {false, "1.0-rc.1", "1.1.0-rc.1"},
		"1.0.0":        {true, "1.0.0", "1.0.0-rc.1"},
		"1.0.0-rc.1":   {true, "1.0.0-rc.1", "1.0.0-rc.10"},
		"2-rc1":        {true, "2-rc1", "2"},
		"1.0.0-rc.107": {true, "1.0.0-rc.107", "1.0.0"},
	} {
		track, err := wanted.ParseTrack(text)
		if err != nil {
			t.Fatal(err)
		}
		if track.IsExact() != want.isExact || !track.Includes(want.includes) || want.excludes != "" && track.Includes(want.excludes) {
			t.Errorf("%s: got IsExact %v, Includes(%s) %v and Includes(%s) %v", text, track.IsExact(),
				want.includes, track.Includes(want.includes), want.excludes, track.Includes(want.excludes))
		}
	}
	for _, invalid := range []string{"-rc.1", "1.0.0-", "1.0.0-rc.", "1.0.0-../x", "1.0.0-rc/1", "v1.0.0-rc.1"} {
		if _, err := wanted.ParseTrack(invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
}

const handWritten = `# My tools
note = """
[packages]
node = "not this one"
"""
catalogue = [ # mine
  "~/recipes", # ]
]

[packages] # the important ones
# JavaScript
node   =  "22"   # until work moves on
"jq" = 'latest'

# Below are other settings.
[other]
node = "untouched"
`

func TestSetChangesOnlyTheTrack(t *testing.T) {
	l := listWith(t, handWritten)
	change, err := l.Set("node", "23.1.0")
	commit(t, change, err)
	change, err = l.Set("jq", "1.7")
	commit(t, change, err)
	want := strings.Replace(handWritten, `"22"`, `"23.1.0"`, 1)
	expectText(t, l, strings.Replace(want, `'latest'`, `"1.7"`, 1))
	if info, err := os.Stat(l.Path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file is now %v (err %v), want its mode kept", info, err)
	}
}

func TestSetAddsAPackageAfterTheOthers(t *testing.T) {
	l := listWith(t, handWritten)
	change, err := l.Set("fd", "latest")
	commit(t, change, err)
	expectText(t, l, strings.Replace(handWritten, "'latest'\n", "'latest'\nfd = \"latest\"\n", 1))
}

func TestRemoveDeletesOnlyThatEntry(t *testing.T) {
	l := listWith(t, handWritten)
	change, err := l.Remove("node")
	commit(t, change, err)
	expectText(t, l, strings.Replace(handWritten, "node   =  \"22\"   # until work moves on\n", "", 1))
	change, err = l.Remove("nosuch")
	commit(t, change, err)
}

func TestSetInFilesOfOtherShapes(t *testing.T) {
	tests := map[string]struct{ before, after string }{
		"empty":            {"", "[packages]\nfd = \"9\"\n"},
		"no packages":      {"# hi", "# hi\n\n[packages]\nfd = \"9\"\n"},
		"empty packages":   {"[packages]\n\n[other]\n", "[packages]\nfd = \"9\"\n\n[other]\n"},
		"no last newline":  {"[packages]\njq = \"1\"", "[packages]\njq = \"1\"\nfd = \"9\"\n"},
		"after dotted key": {"packages.jq = \"1\"\n[x]\n", "packages.jq = \"1\"\npackages.fd = \"9\"\n[x]\n"},
		"byte order mark":  {"\ufeff[packages]\nfd = \"8\"\n", "\ufeff[packages]\nfd = \"9\"\n"},
		"not a number":     {"[x]\ny = nan\n[packages]\n", "[x]\ny = nan\n[packages]\nfd = \"9\"\n"},
		"dotted key":       {"packages.fd = \"8\" # x\n", "packages.fd = \"9\" # x\n"},
		"already the same": {"[packages]\nfd = '9'", "[packages]\nfd = '9'"},
		"tricky strings": {
			"a = \"\"\"x\\\"\"\"\"\"\nb = '''\n[packages]'''\nc = \"\\\\\" # \"\n[packages]\nfd = \"8\"\n",
			"a = \"\"\"x\\\"\"\"\"\"\nb = '''\n[packages]'''\nc = \"\\\\\" # \"\n[packages]\nfd = \"9\"\n",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			l := listWith(t, tt.before)
			change, err := l.Set("fd", "9")
			commit(t, change, err)
			expectText(t, l, tt.after)
		})
	}
}

func TestFilesThatCannotBeEditedSafelyAreLeftAlone(t *testing.T) {
	for name, text := range map[string]string{
		"invalid":      "[packages",
		"inline table": "packages = { jq = \"1\" }\n",
		"not a table":  "packages = 3\n",
		"many tables":  "[[packages]]\njq = \"1\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			l := listWith(t, text)
			if _, err := l.Set("fd", "9"); err == nil || !strings.Contains(err.Error(), l.Path) {
				t.Errorf("got error %v, want one naming the file", err)
			}
			expectText(t, l, text)
		})
	}
}

func TestEntryThatCannotBeRemovedIsAnError(t *testing.T) {
	const text = "packages = { fd = \"8\", jq = \"1\" }\n"
	l := listWith(t, text)
	if _, err := l.Remove("fd"); err == nil || !strings.Contains(err.Error(), l.Path) {
		t.Errorf("got error %v, want one naming the file", err)
	}
	expectText(t, l, text)
}

func TestDiscardedChangeLeavesNothingBehind(t *testing.T) {
	l := listWith(t, handWritten)
	change, err := l.Set("node", "23")
	if err != nil {
		t.Fatal(err)
	}
	change.Discard()
	expectText(t, l, handWritten)
	if files, err := os.ReadDir(filepath.Dir(l.Path)); err != nil || len(files) != 1 {
		t.Errorf("found %v (err %v), want only the Wanted List", files, err)
	}
}

func TestSymlinkedWantedListStaysASymlink(t *testing.T) {
	real := listWith(t, "[packages]\n")
	l := wanted.List{Path: filepath.Join(t.TempDir(), "punch.toml")}
	if err := os.Symlink(real.Path, l.Path); err != nil {
		t.Fatal(err)
	}
	change, err := l.Set("fd", "9")
	commit(t, change, err)
	expectText(t, real, "[packages]\nfd = \"9\"\n")
}
