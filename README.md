# Atomic Punch

**Your favourite command-line tools, straight from the people who make them.**

One command to install. One command to undo. No `sudo`, ever.

[![CI](https://github.com/glsorre/atomic-punch/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/glsorre/atomic-punch/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/glsorre/atomic-punch)](https://github.com/glsorre/atomic-punch/releases/latest)
[![Licence](https://img.shields.io/github/license/glsorre/atomic-punch)](LICENSE)

```sh
curl -fsSL https://raw.githubusercontent.com/glsorre/atomic-punch/master/install.sh | sh
```

**[Get started](#install)** · [See the tools](#available-tools) · [Compare with Homebrew](#why-not-just-use-homebrew)

## Why you'll like it

- **The real thing.** You get the exact build each author publishes, not a repackaged
  one. (Python publishes no portable build, so [that one](#python) comes from Astral.)
- **Upgrade without fear.** Bad release? `punch rollback` brings the previous version
  back, even offline, and upgrades skip the bad one from then on.
- **A new machine in one step.** Copy one small file, run `punch sync`, and your tools
  are back.
- **Your versions, your rules.** Follow the newest release, stay on Node 22, or stick to
  one exact version. Upgrades respect your choice.
- **Verified downloads.** Every tool in the catalogue is checked against a known
  checksum before it is installed.
- **A tidy system.** Everything lives in one folder in your home directory. Delete it,
  and it's all gone.

## Install

Run this in your terminal:

```sh
curl -fsSL https://raw.githubusercontent.com/glsorre/atomic-punch/master/install.sh | sh
```

Add this line to your shell's startup file, such as `~/.zshrc` or `~/.bashrc`, and open
a new terminal:

```sh
export PATH="$HOME/.punch/bin:$PATH"
```

That's it. `punch` runs on Macs with Apple Silicon, and on Linux with glibc (such as
Debian, Ubuntu or Fedora) on x86-64 and arm64.

> [!NOTE]
> Atomic Punch is young: a personal project with a small selection of tools.
> [Tell me](https://github.com/glsorre/atomic-punch/issues) what's missing or broken.

## See it in action

Get [ripgrep](https://github.com/BurntSushi/ripgrep), a fast search tool whose command is
`rg`:

```console
$ punch install ripgrep
Installed ripgrep 16.0.0
$ rg --version
ripgrep 16.0.0 (rev 669cb4c755)
```

Changed your mind about an upgrade? Take it back:

```console
$ punch rollback ripgrep
Rolled back ripgrep from 16.0.0 to 14.1.1
```

## Available tools

| Name | What it is |
|---|---|
| [`actionlint`](https://github.com/rhysd/actionlint) | Find mistakes in GitHub Actions workflows |
| [`age`](https://github.com/FiloSottile/age) | Encrypt files with small keys or passphrases |
| [`atuin`](https://github.com/atuinsh/atuin) | Searchable shell history |
| [`bat`](https://github.com/sharkdp/bat) | `cat` with syntax highlighting |
| [`biome`](https://github.com/biomejs/biome) | Format and lint JavaScript, TypeScript, CSS and more |
| [`bottom`](https://github.com/ClementTsang/bottom) | Processes and system usage in a terminal interface, `btm` |
| [`bun`](https://github.com/oven-sh/bun) | JavaScript runtime, bundler and package manager |
| [`cmake`](https://github.com/Kitware/CMake) | Build system for C, C++ and more, with `ctest` and `cpack` |
| [`delta`](https://github.com/dandavison/delta) | Readable diffs for Git |
| [`deno`](https://github.com/denoland/deno) | JavaScript and TypeScript runtime |
| [`difftastic`](https://github.com/Wilfred/difftastic) | Diffs that understand the syntax of code, `difft` |
| [`direnv`](https://github.com/direnv/direnv) | Environment variables for each directory |
| [`dotnet`](https://dotnet.microsoft.com) | .NET SDK, for C#, F# and Visual Basic |
| [`duckdb`](https://github.com/duckdb/duckdb) | SQL database for analysis, which also reads CSV, JSON and Parquet files |
| [`dust`](https://github.com/bootandy/dust) | See what takes up disk space |
| [`fd`](https://github.com/sharkdp/fd) | A simpler `find` |
| [`fzf`](https://github.com/junegunn/fzf) | Fuzzy finder for any list |
| [`gh`](https://github.com/cli/cli) | GitHub on the command line |
| [`git-lfs`](https://github.com/git-lfs/git-lfs) | Large files in Git |
| [`gitleaks`](https://github.com/gitleaks/gitleaks) | Find secrets in Git repositories and files |
| [`glow`](https://github.com/charmbracelet/glow) | Read Markdown in the terminal |
| [`go`](https://go.dev) | The Go programming language |
| [`helix`](https://github.com/helix-editor/helix) | The Helix editor, `hx` |
| [`hyperfine`](https://github.com/sharkdp/hyperfine) | Measure how long commands take |
| [`java`](https://adoptium.net) | Java development kit, Eclipse Temurin |
| [`jj`](https://github.com/jj-vcs/jj) | Jujutsu, a version control system that works with Git |
| [`jq`](https://github.com/jqlang/jq) | Query and transform JSON |
| [`just`](https://github.com/casey/just) | Save and run a project's commands |
| [`k9s`](https://github.com/derailed/k9s) | Kubernetes clusters in a terminal interface |
| [`kind`](https://github.com/kubernetes-sigs/kind) | Run local Kubernetes clusters in Docker or Podman |
| [`lazydocker`](https://github.com/jesseduffield/lazydocker) | Docker in a terminal interface |
| [`lazygit`](https://github.com/jesseduffield/lazygit) | Git in a terminal interface |
| [`lsd`](https://github.com/lsd-rs/lsd) | `ls` with colours and icons |
| [`microsandbox`](https://github.com/superradcompany/microsandbox) | Run untrusted code in small virtual machines, `msb`; needs KVM on Linux |
| [`neovim`](https://github.com/neovim/neovim) | The Neovim editor, `nvim` |
| [`ninja`](https://github.com/ninja-build/ninja) | A small, fast build system |
| [`node`](https://nodejs.org) | Node.js, with `npm` |
| [`nushell`](https://github.com/nushell/nushell) | A shell that works with structured data, `nu` |
| [`pandoc`](https://github.com/jgm/pandoc) | Convert documents between formats |
| [`pnpm`](https://github.com/pnpm/pnpm) | Fast package manager for JavaScript projects, with `pnpx` |
| [`python`](https://github.com/astral-sh/python-build-standalone) | Python, in the portable builds made by Astral |
| [`ripgrep`](https://github.com/BurntSushi/ripgrep) | Fast search in files, `rg` |
| [`ruff`](https://github.com/astral-sh/ruff) | Lint and format Python |
| [`rust`](https://www.rust-lang.org) | The Rust programming language, with `cargo`, `rustfmt` and `clippy` |
| [`sd`](https://github.com/chmln/sd) | A simpler `sed` for find and replace |
| [`shellcheck`](https://github.com/koalaman/shellcheck) | Find mistakes in shell scripts |
| [`shfmt`](https://github.com/mvdan/sh) | Format shell scripts |
| [`sops`](https://github.com/getsops/sops) | Edit encrypted files of secrets, with keys from `age`, PGP or the cloud |
| [`starship`](https://github.com/starship/starship) | A prompt for any shell |
| [`tealdeer`](https://github.com/tealdeer-rs/tealdeer) | Short examples of how to use commands, `tldr` |
| [`trivy`](https://github.com/aquasecurity/trivy) | Find vulnerabilities and misconfigurations in images, files and clusters |
| [`typst`](https://github.com/typst/typst) | Typeset documents from markup |
| [`uv`](https://github.com/astral-sh/uv) | Python packages and projects |
| [`watchexec`](https://github.com/watchexec/watchexec) | Run a command when files change |
| [`xh`](https://github.com/ducaale/xh) | Send HTTP requests, with `xhs` for HTTPS |
| [`yazi`](https://github.com/sxyazi/yazi) | File manager in a terminal interface |
| [`yq`](https://github.com/mikefarah/yq) | Query and change YAML, and also JSON, XML and TOML |
| [`zellij`](https://github.com/zellij-org/zellij) | Terminal workspaces with panes and tabs |
| [`zig`](https://ziglang.org) | The Zig programming language, and a C compiler |
| [`zoxide`](https://github.com/ajeetdsouza/zoxide) | A `cd` that remembers where you go |

Some tools need a recent `punch`. Run `punch upgrade punch` first if yours is older than:

- 0.3.0, for `bottom`, `cmake`, `fzf`, `jj`, `pandoc`, `sops`, `tealdeer`, `yq` and `zellij`
- 0.2.0, for `helix`, `typst`, `watchexec` and the languages [below](#java-net-rust-python-and-zig)

**Don't see yours?** [Add it yourself](#add-your-own-tools) with a file of a few lines.

## Everyday tasks

**Look around.** Run `punch` on its own for a full-screen view of what you have
installed and what has a newer version:

```sh
punch
```

Press `/` to search the catalogue, then `enter` and `i` to install what you picked. `u`
upgrades the selected tool, `U` upgrades them all, and `x` removes one, after asking. If
a change prints more than fits, `o` shows all of it. `q` quits, and it is safe to do so
at any time: an upgrade that did not finish leaves you the version you had.

**Find a tool**, by part of its name:

```sh
punch search git
```

**See what you have installed:**

```sh
punch list
```

**Install a particular version.** Upgrades then keep to what you asked for:

```sh
punch install node          # the newest release; for Node, Java and .NET, the newest long-term support one
punch install node@22       # the newest 22.x
punch install node@22.3.0   # exactly this version, never upgraded
```

**Upgrade** one tool, or all of them:

```sh
punch upgrade ripgrep
punch upgrade
```

**Undo an upgrade.** `punch` keeps the previous version of each tool, so this works
even offline. Later upgrades skip the version you left until a newer one is out:

```sh
punch rollback ripgrep
```

**Remove a tool:**

```sh
punch remove ripgrep
```

`punch` is one of its own tools, so `punch upgrade` upgrades it too. `punch help` has
every command, and explains how to set up shell completions and man pages.

## Java, .NET, Rust, Python and Zig

These need `punch` 0.2.0 or later. An older one says that it does not understand their
recipes, so upgrade `punch` itself first:

```sh
punch upgrade punch
```

### Java

Set `JAVA_HOME`, which some Java tools need. Add this line to your shell's startup
file. It leads to whichever version is active, so it stays right after an upgrade or a
rollback:

```sh
export JAVA_HOME="$HOME/.punch/packages/java/current"
```

Java 11, 16 and later are available.

### .NET

Set `DOTNET_ROOT`, which programs that you build with .NET need when you start them
directly. `dotnet` itself, and `dotnet run`, work without it. Add this line to your
shell's startup file. It leads to whichever version is active, so it stays right after an
upgrade or a rollback:

```sh
export DOTNET_ROOT="$HOME/.punch/packages/dotnet/current"
```

The versions are those of the SDK, such as 10.0.405, not of the runtime in it. On Linux,
.NET also needs the ICU libraries, which a minimal system may lack.

### Rust

`punch install rust` gives you the stable toolchain for your own machine, with upgrades
and rollbacks like any other tool. If you need nightly builds, or to compile for other
targets, use [`rustup`](https://rustup.rs) instead. Either way, Rust needs a C compiler to
link programs: on a Mac, `xcode-select --install` provides one, and on Linux, install
`gcc`.

Programs that you install with `cargo install` go to `~/.cargo/bin`, outside of `punch`.

### Python

`python` comes from [`python-build-standalone`](https://github.com/astral-sh/python-build-standalone).
Python itself publishes no portable build, so thanks go to [Astral](https://astral.sh), the
makers of `uv`, for these. You get `python3` and `python`. With `~/.punch/bin` at the
start of your `PATH`, as [above](#install), they come before your system's own `python3`.

There is no `pip` command, because an upgrade would lose whatever it installed. Do not
use `python3 -m pip install` outside a virtual environment either, for the same reason.
Give each project a virtual environment, which has a `pip` of its own:

```sh
python3 -m venv .venv
.venv/bin/pip install requests
```

Or let [`uv`](https://github.com/astral-sh/uv) look after your projects and their
environments: `punch install uv`.

A virtual environment works only with the release line that made it, such as 3.14. To
stay on one, install `python@3.14`. Otherwise, make your environments again after an
upgrade to a new line.

## Move to a new machine

`punch` keeps the list of tools you asked for in `~/.punch/punch.toml`. On the new
machine, install `punch`, copy that file to the same place, and run:

```sh
punch sync
```

You get the newest versions that fit what you asked for, which may be newer than
those on the old machine. If you keep [recipes of your own](#add-your-own-tools) in
a folder, copy that first.

## Safe by design

Everything stays in `~/.punch`, and `punch` never asks for administrator rights. If
you would rather not pipe a script into your shell unseen, [read it
first](install.sh); it is short.

`punch` compares every download with a known SHA-256 checksum before installing it, or
for an older .NET SDK with the SHA-512 one that Microsoft publishes. That catches files
that were damaged, or swapped after the checksum was recorded. (With a recipe of your
own, the author may publish no checksum. `punch` then warns you, and remembers the one it
saw.)

It does not help if the author's own release was already compromised: you are trusting
each tool's author, as you would when downloading it by hand. For Python, that includes
Astral, who build it.

## Why not just use Homebrew?

Homebrew is great when you want the widest choice: it has thousands of packages, and
handles everything they depend on.

Choose `punch` for the tools you use every day and want straight from their authors, on
the versions you pick, with an undo when an upgrade goes wrong. It takes only tools that
work on their own, so installing one never pulls in others.

You don't have to choose, either. They work side by side: when both have a tool, the one
that comes first in your `PATH` runs.

## Troubleshooting

**"command not found" after installing.** `~/.punch/bin` is not in your `PATH`. Add the
line from [Install](#install) to your shell's startup file and open a new terminal.

**A version that just came out is not offered.** `punch` learns of new releases from a
list that is updated every 6 hours, and it checks that list at most once an hour. To
check right away, run `punch upgrade --refresh`.

**My platform is not supported.** Intel Macs, Windows, and Linux without glibc, such as
Alpine, are not supported.

**I want to uninstall it.** Delete `~/.punch`, which removes `punch` and every tool you
installed with it. That includes programs you installed with the `npm install -g` of a
`node` from `punch`. Then take the `PATH` line out of your startup file, and any for
`JAVA_HOME` or `DOTNET_ROOT`.

## Add your own tools

If a tool's author publishes ready-to-run builds on GitHub, a short file called a recipe
is all `punch` needs. This one is for [hexyl](https://github.com/sharkdp/hexyl), a hex
viewer. Save it as `~/recipes/hexyl.toml`:

```toml
[github]
repo = "sharkdp/hexyl"
tag = "v{version}"

[files]
macos-arm64 = "hexyl-v{version}-aarch64-apple-darwin.tar.gz"
linux-x86_64 = "hexyl-v{version}-x86_64-unknown-linux-gnu.tar.gz"
linux-arm64 = "hexyl-v{version}-aarch64-unknown-linux-gnu.tar.gz"
```

`tag` and `files` are what the author calls the release and its downloads, with
`{version}` in place of the version number.

Tell `punch` where your recipes are by adding this to `~/.punch/punch.toml`:

```toml
[catalogues]
personal = "~/recipes"
```

Then `punch install hexyl` works. `personal` can also be the URL of a git repository,
which is handy if you use more than one machine. For tools whose command has another
name, or that come with man pages and completions, see the recipes in
[`catalogue/`](catalogue).

Think everyone should have it? See [what goes in the shared
catalogue](docs/catalogue-policy.md).

## Licence

[MIT](LICENSE). Each tool you install has a licence of its own.

To work on `punch` itself, start with the [glossary](GLOSSARY.md), the
[design decisions](docs/adr) and [how to release it](docs/releasing.md).
