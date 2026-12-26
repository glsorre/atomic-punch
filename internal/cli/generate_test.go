package cli_test

import (
	"strings"
	"testing"
)

const printingManRecipe = demoArchive + `
[generate-man]
demo = ["--man"]
`

const writingManRecipe = demoArchive + `
[generate-man]
demo = ["man-pages", "--to={directory}"]
`

// publishProgram publishes a version of demo that is just a program.
func (m *machine) publishProgram(version, program string) {
	m.t.Helper()
	m.publish(archiveRelease(version, ".tar.gz", tarball(m.t, entry{name: "demo", mode: 0o755, content: program})))
}

func TestManPageIsPrintedByThePackage(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", printingManRecipe)
	m.publishProgram("1.0.0", "#!/bin/sh\necho \"page for $*\"\n")
	m.mustPunch("install", "demo")
	m.expectShared(manPage, "page for --man\n")
}

func TestManPagesAreWrittenByThePackage(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", writingManRecipe)
	m.publishProgram("1.0.0", `#!/bin/sh
dir="${2#--to=}"
mkdir -p "$dir/man1"
echo "top of $1" > "$dir/demo.1"
echo sub > "$dir/man1/demo-sub.1"
echo config > "$dir/demo.5"
echo about > "$dir/README"
`)
	m.mustPunch("install", "demo")
	m.expectShared(manPage, "top of man-pages\n")
	m.expectShared("man/man1/demo-sub.1", "sub\n")
	m.expectShared("man/man5/demo.5", "config\n")

	// The next version has fewer pages.
	m.publishProgram("2.0.0", "#!/bin/sh\necho new > \"${2#--to=}/demo.1\"\n")
	m.mustPunch("install", "demo")
	m.expectShared(manPage, "new\n")
	m.expectNotShared("man/man5/demo.5")
}

func TestFailedManPageGenerationOnlyWarns(t *testing.T) {
	tests := map[string]struct{ recipe, program, want string }{
		"error":           {printingManRecipe, "#!/bin/sh\necho no such option >&2\nexit 3\n", "no such option"},
		"no output":       {printingManRecipe, "#!/bin/sh\n", "printed nothing"},
		"no pages":        {writingManRecipe, "#!/bin/sh\necho x > \"${2#--to=}/README\"\n", "wrote none"},
		"error half-way":  {writingManRecipe, "#!/bin/sh\necho x > \"${2#--to=}/demo.1\"\nexit 3\n", "exit status 3"},
		"a link, no page": {writingManRecipe, "#!/bin/sh\nln -s /etc/hosts \"${2#--to=}/demo.1\"\n", "wrote none"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.addRecipe("demo", tt.recipe)
			m.publishProgram("1.0.0", tt.program)
			r := m.mustPunch("install", "demo")
			for _, want := range []string{"Warning: ", "man pages for demo", tt.want} {
				if !strings.Contains(r.stderr, want) {
					t.Errorf("got %q, want a mention of %q", r.stderr, want)
				}
			}
			m.expectListed("demo", "1.0.0")
			m.expectNotShared(manPage)
		})
	}
}

func TestChangingHowManPagesAreGeneratedInstallsAgain(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", demoArchive)
	m.publishProgram("1.0.0", "#!/bin/sh\necho \"page for $*\"\n")
	m.mustPunch("install", "demo")
	m.expectNotShared(manPage)
	m.addRecipe("demo", printingManRecipe)
	m.mustPunch("install", "demo")
	m.expectShared(manPage, "page for --man\n")
}

func TestCompletionsAreGeneratedForTheShellsThatACommandSupports(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", generatingRecipe+`
[completion-shells]
demo = ["bash", "zsh"]
`)
	m.publishProgram("1.0.0", "#!/bin/sh\ncase \"$2\" in *fish) exit 1;; esac\necho \"$2\"\n")
	if r := m.mustPunch("install", "demo"); strings.Contains(r.stderr, "Warning") {
		t.Errorf("got %q, want no warning about fish", r.stderr)
	}
	m.expectShared(bashCompletion, "--shell=bash\n")
	m.expectShared(zshCompletion, "--shell=zsh\n")
	m.expectNotShared(fishCompletion)
}

// The machine is a macos-arm64 one.
func TestManPagesCanDifferForEachPlatform(t *testing.T) {
	m := newMachine(t)
	m.addRecipe("demo", "man = [\"common.1\"]\n"+strings.Replace(demoArchive, "[commands]",
		"linux-arm64 = \"demo-{version}.tar.gz\"\n[commands]", 1)+`
[platform-man]
macos-arm64 = ["mac/*.1"]
linux-arm64 = ["linux/*.1.gz"]
`)
	m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t,
		entry{name: "demo", mode: 0o755, content: script("1.0.0")},
		entry{name: "common.1", mode: 0o644, content: "common"},
		entry{name: "mac/demo.1", mode: 0o644, content: "mac"},
	)))
	if r := m.mustPunch("install", "demo"); strings.Contains(r.stderr, "Warning") {
		t.Errorf("got %q, want no warning about the page for Linux", r.stderr)
	}
	m.expectShared("man/man1/common.1", "common")
	m.expectShared(manPage, "mac")
}

func TestGeneratedManPageDoesNotReplaceABundledOne(t *testing.T) {
	for name, generating := range map[string]string{"printed": printingManRecipe, "written": writingManRecipe} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.addRecipe("demo", "man = [\"doc/*.1\"]\n"+generating)
			m.publish(archiveRelease("1.0.0", ".tar.gz", tarball(t,
				entry{name: "demo", mode: 0o755, content: "#!/bin/sh\necho generated\n[ -z \"$2\" ] || echo generated > \"${2#--to=}/demo.1\"\n"},
				entry{name: "doc/demo.1", mode: 0o644, content: "bundled"},
			)))
			if r := m.mustPunch("install", "demo"); !strings.Contains(r.stderr, "already has demo.1") {
				t.Errorf("got %q, want a warning about the page", r.stderr)
			}
			m.expectShared(manPage, "bundled")
		})
	}
}
