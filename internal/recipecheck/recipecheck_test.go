package recipecheck_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glsorre/atomic-punch/internal/cli"
	"github.com/glsorre/atomic-punch/internal/githubtest"
	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/recipecheck"
)

// unpublished stands for a program that its Upstream has not released.
const unpublished = ""

// check checks a Catalogue with a Recipe for each of the programs, which are
// bare executables. extra is added to the start of every Recipe.
func check(t *testing.T, extra string, programs map[string]string) (output string, err error) {
	t.Helper()
	root := t.TempDir()
	var releases []githubtest.Release
	for name, program := range programs {
		text := extra + "\n[github]\nrepo = \"acme/" + name + "\"\ntag = \"v{version}\"\n[files]\nmacos-arm64 = \"" + name + "\"\n"
		if err := os.WriteFile(filepath.Join(root, name+".toml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if program == unpublished {
			continue
		}
		releases = append(releases, githubtest.Release{Repo: "acme/" + name, Tag: "v1.0.0",
			Files: []githubtest.File{{Name: name, Content: program}}})
	}
	var log bytes.Buffer
	err = recipecheck.Run(t.Context(), cli.App{
		Home:      filepath.Join(root, ".punch"),
		Catalogue: root,
		GitHubURL: githubtest.Start(t, releases...),
		Platform:  recipe.MacOSARM64,
	}, &log)
	return log.String(), err
}

// onlyVersion is a program that knows no option but --version.
const onlyVersion = "#!/bin/sh\n[ \"$*\" = --version ] && echo demo 1.0.0\n"

func TestWorkingRecipesPass(t *testing.T) {
	output, err := check(t, "", map[string]string{
		"one": onlyVersion,
		// Like npm, it finds a command of its own Package on the PATH.
		"two": "#!/bin/sh\n[ \"$1\" = inner ] && echo found itself || two inner\n",
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	for _, want := range []string{"Installed one 1.0.0", "Installed two 1.0.0", "demo 1.0.0", "found itself"} {
		if !strings.Contains(output, want) {
			t.Errorf("got %q, want a mention of %q", output, want)
		}
	}
}

func TestEveryFailureIsReported(t *testing.T) {
	_, err := check(t, "", map[string]string{
		"broken":  "#!/nonexistent/interpreter\n",
		"failing": "#!/bin/sh\nexit 3\n",
		"working": onlyVersion,
	})
	if err == nil {
		t.Fatal("got no error")
	}
	for _, want := range []string{"broken: ", "failing: ", "exit status 3"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("got %q, want a mention of %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "working") {
		t.Errorf("got %q, want no mention of the working Package", err)
	}
}

// java is a program that also passes for javac, which has a java compile and run
// a program.
const java = `#!/bin/sh
case "$*" in
--version) ;;
*Hello.java) touch Hello.class ;;
*) [ -f Hello.class ] && echo Hello ;;
esac
`

func TestCompilersMustCompile(t *testing.T) {
	programs := map[string]string{"java": java, "javac": java}
	if output, err := check(t, "", programs); err != nil {
		t.Errorf("%v\n%s", err, output)
	}
	programs["javac"] = onlyVersion
	if _, err := check(t, "", programs); err == nil || !strings.Contains(err.Error(), "java: trying it out: ") {
		t.Errorf("got error %v, want one about java", err)
	}
}

// dotnet is a program that has a dotnet create, build and run a program, which
// needs DOTNET_ROOT to be where the dotnet is.
const dotnet = `#!/bin/sh
case "$*" in
--version) ;;
"new console "*) touch Hello.csproj ;;
run)
	[ -f Hello.csproj ] && mkdir -p bin/Debug/net10.0 && cat > bin/Debug/net10.0/Hello <<'END' && chmod +x bin/Debug/net10.0/Hello && echo "Hello, World!"
#!/bin/sh
[ -x "$DOTNET_ROOT/dotnet" ] && echo "Hello, World!"
END
	;;
*) exit 1 ;;
esac
`

func TestDotnetMustBuildAProgramThatRuns(t *testing.T) {
	if output, err := check(t, "", map[string]string{"dotnet": dotnet}); err != nil {
		t.Errorf("%v\n%s", err, output)
	}
	for name, program := range map[string]string{
		"builds nothing":       onlyVersion,
		"program does not run": strings.Replace(dotnet, "$DOTNET_ROOT/dotnet", "$DOTNET_ROOT/nosuch", 1),
	} {
		if _, err := check(t, "", map[string]string{"dotnet": program}); err == nil || !strings.Contains(err.Error(), "dotnet: trying it out: ") {
			t.Errorf("%s: got error %v, want one about dotnet", name, err)
		}
	}
}

// zig is a program that passes for a zig, which can run a program and compile one
// in C.
const zig = `#!/bin/sh
case "$*" in
version) ;;
"run hello.zig") [ -f hello.zig ] && echo Hello >&2 ;;
"cc -o hello hello.c") [ -f hello.c ] && printf '#!/bin/sh\necho Hello\n' > hello && chmod +x hello ;;
*) exit 1 ;;
esac
`

func TestZigMustCompileZigAndC(t *testing.T) {
	if output, err := check(t, "", map[string]string{"zig": zig}); err != nil {
		t.Errorf("%v\n%s", err, output)
	}
	for _, broken := range []string{"run hello.zig", "cc -o hello hello.c"} {
		program := strings.Replace(zig, broken, "nosuch", 1)
		if _, err := check(t, "", map[string]string{"zig": program}); err == nil || !strings.Contains(err.Error(), "zig: trying it out: ") {
			t.Errorf("without %q: got error %v, want one about zig", broken, err)
		}
	}
}

// cargo is a program that passes for a cargo, which can create, format, lint and
// run a program.
const cargo = `#!/bin/sh
case "$*" in
--version) ;;
"new "*) mkdir -p hello/src && touch hello/src/main.rs ;;
"fmt --check") [ -f formatted ] ;;
fmt) touch formatted ;;
"clippy "*) [ -f src/main.rs ] && ! grep -q 'return' src/main.rs ;;
"run --quiet") [ -f src/main.rs ] && echo Hello ;;
*) exit 1 ;;
esac
`

func TestCargoMustFormatLintAndRunAProgram(t *testing.T) {
	if output, err := check(t, "", map[string]string{"rust": onlyVersion, "cargo": cargo}); err != nil {
		t.Errorf("%v\n%s", err, output)
	}
	for name, change := range map[string][2]string{
		"formats nothing":    {"touch formatted", "true"},
		"accepts any format": {"[ -f formatted ]", "true"},
		"lints nothing":      {"! grep -q 'return' src/main.rs", "true"},
		"runs nothing":       {"echo Hello", "true"},
	} {
		programs := map[string]string{"rust": onlyVersion, "cargo": strings.Replace(cargo, change[0], change[1], 1)}
		if _, err := check(t, "", programs); err == nil || !strings.Contains(err.Error(), "rust: trying it out: ") {
			t.Errorf("%s: got error %v, want one about rust", name, err)
		}
	}
}

// python is a program that passes for a python3, which can create a virtual
// environment that has a python and a pip.
const python = `#!/bin/sh
case "$*" in
--version) ;;
"-m venv "*)
	mkdir -p "$3/bin"
	printf '#!/bin/sh\necho "%s"\n' "$PWD/$3" > "$3/bin/python"
	printf '#!/bin/sh\necho "pip 26 from %s/lib"\n' "$PWD/$3" > "$3/bin/pip"
	chmod +x "$3/bin/python" "$3/bin/pip"
	;;
*) exit 1 ;;
esac
`

func TestPythonMustMakeVirtualEnvironments(t *testing.T) {
	if output, err := check(t, "", map[string]string{"python": python, "python3": python}); err != nil {
		t.Errorf("%v\n%s", err, output)
	}
	for name, change := range map[string][2]string{
		"makes none":        {"-m venv ", "nosuch "},
		"python is outside": {`"$PWD/$3" > "$3/bin/python"`, `/usr > "$3/bin/python"`},
		"pip is outside":    {`"$PWD/$3" > "$3/bin/pip"`, `/usr > "$3/bin/pip"`},
	} {
		broken := strings.Replace(python, change[0], change[1], 1)
		for _, programs := range []map[string]string{{"python": broken, "python3": python}, {"python": python, "python3": broken}} {
			if _, err := check(t, "", programs); err == nil || !strings.Contains(err.Error(), "python: trying it out: ") {
				t.Errorf("%s: got error %v, want one about python", name, err)
			}
		}
	}
}

// hx is a program that passes for a Helix that finds its runtime directory.
const hx = `#!/bin/sh
case "$*" in
--version) ;;
"--health rust") printf 'Tree-sitter parser: ✓\nHighlight queries: \033[38;5;10m✓\033[39m\n' ;;
*) exit 1 ;;
esac
`

func TestHelixMustFindItsRuntime(t *testing.T) {
	if output, err := check(t, "", map[string]string{"helix": onlyVersion, "hx": hx}); err != nil {
		t.Errorf("%v\n%s", err, output)
	}
	// Without it, Helix still finds the parser and succeeds.
	program := strings.Replace(hx, "10m✓", "9m✘", 1)
	if _, err := check(t, "", map[string]string{"helix": onlyVersion, "hx": program}); err == nil || !strings.Contains(err.Error(), "helix: trying it out: ") {
		t.Errorf("got error %v, want one about helix", err)
	}
}

// nu is a program that passes for a nu that can add a plugin and then use it.
const nu = `#!/bin/sh
case "$*" in
--version) ;;
"--plugin-config "*" -c plugin add nu_plugin_inc") touch "$2" ;;
"--plugin-config "*" -c "*"| inc --patch") [ -f "$2" ] && echo 1.2.4 ;;
*) exit 1 ;;
esac
`

func TestNushellMustRunAPlugin(t *testing.T) {
	if output, err := check(t, "", map[string]string{"nushell": onlyVersion, "nu": nu}); err != nil {
		t.Errorf("%v\n%s", err, output)
	}
	for name, change := range map[string][2]string{
		"finds no plugin":     {`touch "$2"`, "exit 1"},
		"plugin does nothing": {"echo 1.2.4", "echo 1.2.3"},
	} {
		program := strings.Replace(nu, change[0], change[1], 1)
		if _, err := check(t, "", map[string]string{"nushell": onlyVersion, "nu": program}); err == nil || !strings.Contains(err.Error(), "nushell: trying it out: ") {
			t.Errorf("%s: got error %v, want one about nushell", name, err)
		}
	}
}

// cmake is a program that passes for a cmake that can configure and build a project.
const cmake = `#!/bin/sh
case "$*" in
--version) ;;
"-S . -B build") [ -f CMakeLists.txt ] && mkdir build && touch build/CMakeCache.txt ;;
"--build build") [ -f build/CMakeCache.txt ] && printf '#!/bin/sh\necho Hello\n' > build/hello && chmod +x build/hello ;;
*) exit 1 ;;
esac
`

func TestCMakeMustConfigureAndBuildAProject(t *testing.T) {
	if output, err := check(t, "", map[string]string{"cmake": cmake}); err != nil {
		t.Errorf("%v\n%s", err, output)
	}
	for name, change := range map[string][2]string{
		"cannot configure": {"-S . -B build", "nosuch"},
		"cannot build":     {"--build build", "nosuch"},
		"builds wrongly":   {"echo Hello", "echo Goodbye"},
	} {
		program := strings.Replace(cmake, change[0], change[1], 1)
		if _, err := check(t, "", map[string]string{"cmake": program}); err == nil || !strings.Contains(err.Error(), "cmake: trying it out: ") {
			t.Errorf("%s: got error %v, want one about cmake", name, err)
		}
	}
}

// pnpm is a program that passes for a pnpm that finds the node-gyp it brings.
const pnpm = `#!/bin/sh
case "$*" in
--version) ;;
"--silent run where") [ -f package.json ] && echo /packages/pnpm/dist/node-gyp-bin/node-gyp ;;
*) exit 1 ;;
esac
`

func TestPnpmMustFindItsNodeGyp(t *testing.T) {
	if output, err := check(t, "", map[string]string{"pnpm": pnpm}); err != nil {
		t.Errorf("%v\n%s", err, output)
	}
	// The user may have another one.
	program := strings.Replace(pnpm, "/packages/pnpm/dist/node-gyp-bin/", "/usr/bin/", 1)
	if _, err := check(t, "", map[string]string{"pnpm": program}); err == nil || !strings.Contains(err.Error(), "pnpm: trying it out: ") {
		t.Errorf("got error %v, want one about pnpm", err)
	}
}

// age is a program that passes for an age that finds its batchpass plugin.
const age = `#!/bin/sh
case "$*" in
--version) ;;
"-e -j batchpass") [ -n "$AGE_PASSPHRASE" ] && sed 's/^/sealed /' ;;
"-d -j batchpass hello.age") [ -n "$AGE_PASSPHRASE" ] && sed 's/^sealed //' hello.age ;;
*) exit 1 ;;
esac
`

func TestAgeMustUseAPlugin(t *testing.T) {
	if output, err := check(t, "", map[string]string{"age": age}); err != nil {
		t.Errorf("%v\n%s", err, output)
	}
	for name, change := range map[string][2]string{
		"cannot encrypt":   {"-e -j batchpass", "nosuch"},
		"cannot decrypt":   {"-d -j batchpass", "nosuch"},
		"decrypts wrongly": {"s/^sealed //", ""},
	} {
		program := strings.Replace(age, change[0], change[1], 1)
		if _, err := check(t, "", map[string]string{"age": program}); err == nil || !strings.Contains(err.Error(), "age: trying it out: ") {
			t.Errorf("%s: got error %v, want one about age", name, err)
		}
	}
}

func TestFailedInstallIsReported(t *testing.T) {
	_, err := check(t, "", map[string]string{"demo": unpublished, "working": onlyVersion})
	if err == nil || !strings.Contains(err.Error(), "demo: cannot be installed") {
		t.Errorf("got error %v, want one about the install", err)
	}
	if err != nil && strings.Contains(err.Error(), "working") {
		t.Errorf("got %q, want no mention of the working Package", err)
	}
}

func TestWarningsAreFailures(t *testing.T) {
	_, err := check(t, `man = ["demo.1"]`, map[string]string{"demo": onlyVersion})
	if err == nil || !strings.Contains(err.Error(), "no man pages from demo.1") {
		t.Errorf("got error %v, want one about the missing man page", err)
	}
}

func TestMisnamedRecipeIsReported(t *testing.T) {
	_, err := check(t, "", map[string]string{"Misnamed": onlyVersion, "working": onlyVersion})
	if err == nil || !strings.Contains(err.Error(), `"Misnamed" is not a valid Package name`) {
		t.Errorf("got error %v, want one about the name", err)
	}
}
