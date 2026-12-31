// Package recipecheck finds out whether the Recipes in a Catalogue directory
// work on this machine, by installing their Packages for real.
package recipecheck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/glsorre/atomic-punch/internal/cli"
	"github.com/glsorre/atomic-punch/internal/recipe"
)

// harmlessArgs has the arguments with which to run the commands that do not
// support --version, or for which it is not enough. With none, gofmt formats its
// empty input.
var harmlessArgs = map[string][]string{
	"go":    {"version"},
	"gofmt": {},
	"zig":   {"version"},
	"k9s":   {"version"},

	// With --version alone, sops also asks GitHub for its latest version.
	"sops": {"--version", "--disable-version-check"},

	"pandoc-lua": {"-v"},

	"nu_plugin_formats": {"--help"},
	"nu_plugin_gstat":   {"--help"},
	"nu_plugin_inc":     {"--help"},
	"nu_plugin_polars":  {"--help"},
	"nu_plugin_query":   {"--help"},
}

// trials has a shell script for each Package that takes more than running its
// commands to try out. It starts in an empty directory and must succeed.
var trials = map[string]string{
	// age looks for its plugins on the PATH. batchpass takes the passphrase from
	// the environment, where age itself would ask for it.
	"age": `
export AGE_PASSPHRASE=secret
echo Hello | age -e -j batchpass > hello.age
test "$(age -d -j batchpass hello.age)" = Hello
`,
	// direnv runs .envrc files with the system's bash.
	"direnv": `
echo 'export GREETING=Hello' > .envrc
direnv allow .
test "$(direnv exec . sh -c 'echo "$GREETING"')" = Hello
`,
	// git runs git-lfs, which must replace the file's content with a pointer to it.
	"git-lfs": `
git init --quiet
git lfs install --local
git lfs track '*.bin'
echo Hello > hello.bin
git add hello.bin
git show :hello.bin | grep '^oid sha256:'
`,
	// hx starts without its runtime directory too, but then has no queries.
	"helix": `
hx --health rust | grep 'Highlight queries:.*✓'
`,
	// On macOS, nu looks for plugins next to the link that it was started through. It
	// can only use one that was added before it started.
	"nushell": `
nu --plugin-config "$PWD/plugins" -c 'plugin add nu_plugin_inc'
test "$(nu --plugin-config "$PWD/plugins" -c '"1.2.3" | inc --patch')" = 1.2.4
`,
	// sbx --version works without its helpers too. diagnose itself fails as nothing has
	// started the daemon, so only its output counts.
	"sbx": `
sbx --no-input diagnose > diagnosis || true
grep '✓ mkfs.erofs' diagnosis
grep '✓ mkfs.ext4' diagnosis
`,
	// cmake does nothing without its data files, and needs more of them to find out
	// about the system's C compiler.
	"cmake": `
echo 'cmake_minimum_required(VERSION 3.10)' > CMakeLists.txt
echo 'project(Hello C)' >> CMakeLists.txt
echo 'add_executable(hello hello.c)' >> CMakeLists.txt
echo '#include <stdio.h>' > hello.c
echo 'int main(void) { return puts("Hello") < 0; }' >> hello.c
cmake -S . -B build
cmake --build build
test "$(build/hello)" = Hello
`,
	// pnpm puts the node-gyp of its own Package on the PATH of the scripts it runs.
	"pnpm": `
echo '{"scripts": {"where": "command -v node-gyp"}}' > package.json
pnpm --silent run where | grep '/dist/node-gyp-bin/node-gyp$'
`,
	"java": `
echo 'public class Hello { public static void main(String[] args) { System.out.println("Hello"); } }' > Hello.java
javac Hello.java
test "$(java -cp . Hello)" = Hello
`,
	// The program is also started directly, with DOTNET_ROOT set as users set it.
	// The first settings keep dotnet from leaving servers running.
	"dotnet": `
export MSBUILDDISABLENODEREUSE=1 UseSharedCompilation=false
export DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_GENERATE_ASPNET_CERTIFICATE=false
dotnet new console --name Hello --output .
test "$(dotnet run)" = "Hello, World!"
export DOTNET_ROOT="$(dirname "$(command -v dotnet)")/../packages/dotnet/current"
test "$(bin/Debug/net*/Hello)" = "Hello, World!"
`,
	// zig brings a C library, which the second program needs. The first one prints
	// to stderr.
	"zig": `
echo 'pub fn main() void { @import("std").debug.print("Hello", .{}); }' > hello.zig
test "$(zig run hello.zig 2>&1)" = Hello
echo '#include <stdio.h>' > hello.c
echo 'int main(void) { return puts("Hello") < 0; }' >> hello.c
zig cc -o hello hello.c
test "$(./hello)" = Hello
`,
	// The first program is badly formatted, and has a return that clippy objects to.
	// cargo would prefer the cargo-fmt of a rustup in its usual CARGO_HOME.
	"rust": `
export CARGO_HOME="$PWD/cargo-home"
cargo new --vcs none hello
cd hello
echo 'fn hello()->&'"'static"' str{return "Hello";} fn main(){println!("{}",hello());}' > src/main.rs
if cargo fmt --check; then exit 1; fi
cargo fmt
cargo fmt --check
if cargo clippy --quiet -- --deny warnings; then exit 1; fi
echo 'fn main() { println!("Hello"); }' > src/main.rs
cargo clippy --quiet -- --deny warnings
test "$(cargo run --quiet)" = Hello
`,
	// Each command makes a virtual environment, which must use its own directory and
	// not the Package's. The modules imported need libraries that the build brings.
	"python": `
for python in python3 python; do
	"$python" -m venv "$python-env"
	prefix="$("$python-env/bin/python" -c 'import ctypes, lzma, sqlite3, ssl, sys; print(sys.prefix)')"
	test "$(cd "$prefix" && pwd -P)" = "$(cd "$python-env" && pwd -P)"
	"$python-env/bin/pip" --version | grep "/$python-env/lib"
done
`,
}

// commandTimeout is generous because a system may scan a program when it first
// runs.
const commandTimeout = time.Minute

// Run installs every Package in the directory app.Catalogue, all into app.Home,
// so that two that provide the same command are found too. It runs the commands
// of each, then the trials of those that have one, and logs what everything
// prints. The error names every failure. A warning is one: it means that
// something the Recipe promises, such as a man page, is missing.
func Run(ctx context.Context, app cli.App, log io.Writer) error {
	// Unlike recipe.Names, this includes files whose name is not valid, which
	// then fail to install.
	paths, err := filepath.Glob(filepath.Join(app.Catalogue, "*.toml"))
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("found no Recipes in %s", app.Catalogue)
	}
	var failures []error
	var installed []string
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".toml")
		var messages bytes.Buffer
		app.Stdout, app.Stderr = log, io.MultiWriter(log, &messages)
		if code := app.Run(ctx, []string{"install", name}); code != 0 {
			failures = append(failures, fmt.Errorf("%s: cannot be installed: %s", name, lastLine(messages.String())))
			continue
		}
		installed = append(installed, name)
		for line := range strings.Lines(messages.String()) {
			if strings.HasPrefix(line, "Warning: ") {
				failures = append(failures, fmt.Errorf("%s: %s", name, strings.TrimSpace(line)))
			}
		}
		r, err := recipe.Load(app.Catalogue, name, app.Version)
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		for _, command := range slices.Sorted(maps.Keys(r.Commands)) {
			if err := runCommand(ctx, filepath.Join(app.Home, "bin"), command, log); err != nil {
				failures = append(failures, fmt.Errorf("%s: running %s: %w", name, command, err))
			}
		}
	}
	for _, name := range installed {
		if trial, ok := trials[name]; ok {
			if err := runTrial(ctx, filepath.Join(app.Home, "bin"), trial, log); err != nil {
				failures = append(failures, fmt.Errorf("%s: trying it out: %w", name, err))
			}
		}
	}
	return errors.Join(failures...)
}

func lastLine(text string) string {
	text = strings.TrimSpace(text)
	return text[strings.LastIndex(text, "\n")+1:]
}

// runCommand runs a command in binDir.
func runCommand(ctx context.Context, binDir, command string, log io.Writer) error {
	args, ok := harmlessArgs[command]
	if !ok {
		args = []string{"--version"}
	}
	fmt.Fprintf(log, "Running %s %q\n", command, args)
	return runProgram(ctx, binDir, "", log, filepath.Join(binDir, command), args...)
}

// runTrial runs a script in a new directory.
func runTrial(ctx context.Context, binDir, script string, log io.Writer) (err error) {
	dir, err := os.MkdirTemp("", "trial-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	fmt.Fprintf(log, "Trying out %s\n", strings.TrimSpace(script))
	return runProgram(ctx, binDir, dir, log, "/bin/sh", "-ec", script)
}

// runProgram runs a program in dir, or here if that is "". The first directory on
// its PATH is binDir: npm needs the node of its own Package there.
func runProgram(ctx context.Context, binDir, dir string, log io.Writer, program string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	run := exec.CommandContext(ctx, program, args...)
	run.Dir = dir
	run.Env = append(os.Environ(), "PATH="+binDir+string(filepath.ListSeparator)+os.Getenv("PATH"))
	run.Stdout, run.Stderr = log, log
	run.WaitDelay = time.Second // for children that outlive it
	return run.Run()
}
