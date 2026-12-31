<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
  <img src="assets/logo.svg" width="160" alt="Atomic Punch logo: a robot's rocket fist in flight">
</picture>

# Atomic Punch

**A curated list of command-line tools, straight from the people who make them.**

One command to install. One command to undo. No `sudo`, ever.

[![CI](https://github.com/glsorre/atomic-punch/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/glsorre/atomic-punch/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/glsorre/atomic-punch)](https://github.com/glsorre/atomic-punch/releases/latest)
[![Licence](https://img.shields.io/github/license/glsorre/atomic-punch)](LICENSE)

[Install](#install) · [The curated list](#the-curated-list) · [Your own tools](#your-personal-catalogue) · [How it compares](#how-it-compares) · [Documentation](#documentation)

</div>

```console
$ punch install ripgrep
Installed ripgrep 16.0.0
$ punch rollback ripgrep
Rolled back ripgrep from 16.0.0 to 14.1.1
```

## Why `punch`

- **Hand-picked, not everything.** About 70 tools, one for each job, chosen by
  [written rules](docs/catalogue-policy.md). Less to search through, less to weigh up.
- **The real thing.** You get the exact build each author publishes, not a repackaged
  one. (Python's comes from Astral.)
- **Upgrade without fear.** Bad release? `punch rollback` brings the previous version
  back, even offline, and upgrades skip the bad one from then on.
- **Verified downloads.** Every tool on the list is checked against a known checksum
  before it is installed.
- **One tidy folder.** Everything lives in `~/.punch`. A new machine takes one small
  file and `punch sync`.

## Install

Run this in your terminal. If you would rather not pipe a script into your shell
unseen, [read it first](install.sh); it is short.

```sh
curl -fsSL https://raw.githubusercontent.com/glsorre/atomic-punch/master/install.sh | sh
```

Add this line to your shell's startup file, such as `~/.zshrc` or `~/.bashrc`, and open
a new terminal:

```sh
export PATH="$HOME/.punch/bin:$PATH"
```

That's all `punch` needs. For tab completion of `punch` itself and of your tools' commands,
also add the lines for your shell.

zsh, in `~/.zshrc`, before any other use of `compinit`:

```sh
fpath=("$HOME/.punch/share/zsh/site-functions" $fpath)
autoload -Uz compinit && compinit
```

bash, in `~/.bashrc`, with bash 4.2 or later and bash-completion 2 installed (the bash that
comes with macOS is too old):

```sh
export XDG_DATA_DIRS="$HOME/.punch/share:${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
```

fish, in `~/.config/fish/config.fish`:

```fish
set -a fish_complete_path "$HOME/.punch/share/fish/vendor_completions.d"
```

Man pages need nothing more: `man` finds them through your `PATH`. If you set `MANPATH`
yourself, add `~/.punch/share/man` to it.

`punch` runs on Macs with Apple Silicon, and on Linux with glibc (such as Debian, Ubuntu
or Fedora) on x86-64 and arm64.

> [!NOTE]
> Atomic Punch is young, and a personal project.
> [Tell me](https://github.com/glsorre/atomic-punch/issues) what's missing or broken.

## The curated list

This is not an index of everything that can be downloaded. It is small on purpose: the
tools a command-line developer setting up a new machine would recognise. Each one:

- is the one choice for its job, unless two are truly different, such as Neovim and Helix
- comes ready to run from its author, and works on its own
- is built for every platform `punch` supports
- is maintained, with a release in the past 24 months when it was added
- is published with a checksum

The [catalogue policy](docs/catalogue-policy.md) has the full rules, and records what was
declined and why.

### Find and manage files

| Name | What it is |
|---|---|
| [`bat`](https://github.com/sharkdp/bat) | `cat` with syntax highlighting |
| [`dust`](https://github.com/bootandy/dust) | See what takes up disk space |
| [`fd`](https://github.com/sharkdp/fd) | A simpler `find` |
| [`fzf`](https://github.com/junegunn/fzf) | Fuzzy finder for any list |
| [`lsd`](https://github.com/lsd-rs/lsd) | `ls` with colours and icons |
| [`rclone`](https://github.com/rclone/rclone) | Copy and sync files with cloud storage |
| [`ripgrep`](https://github.com/BurntSushi/ripgrep) | Fast search in files, `rg` |
| [`sd`](https://github.com/chmln/sd) | A simpler `sed` for find and replace |
| [`yazi`](https://github.com/sxyazi/yazi) | File manager in a terminal interface |
| [`zoxide`](https://github.com/ajeetdsouza/zoxide) | A `cd` that remembers where you go |

### Shell and terminal

| Name | What it is |
|---|---|
| [`atuin`](https://github.com/atuinsh/atuin) | Searchable shell history |
| [`bottom`](https://github.com/ClementTsang/bottom) | Processes and system usage in a terminal interface, `btm` |
| [`chezmoi`](https://github.com/twpayne/chezmoi) | Keep your dotfiles in step across machines |
| [`direnv`](https://github.com/direnv/direnv) | Environment variables for each directory |
| [`nushell`](https://github.com/nushell/nushell) | A shell that works with structured data, `nu` |
| [`starship`](https://github.com/starship/starship) | A prompt for any shell |
| [`tealdeer`](https://github.com/tealdeer-rs/tealdeer) | Short examples of how to use commands, `tldr` |
| [`vivid`](https://github.com/sharkdp/vivid) | Colour themes for file listings, through `LS_COLORS` |
| [`zellij`](https://github.com/zellij-org/zellij) | Terminal workspaces with panes and tabs |

### Editors

| Name | What it is |
|---|---|
| [`helix`](https://github.com/helix-editor/helix) | The Helix editor, `hx` |
| [`neovim`](https://github.com/neovim/neovim) | The Neovim editor, `nvim` |

### Git and version control

| Name | What it is |
|---|---|
| [`delta`](https://github.com/dandavison/delta) | Readable diffs for Git |
| [`difftastic`](https://github.com/Wilfred/difftastic) | Diffs that understand the syntax of code, `difft` |
| [`gh`](https://github.com/cli/cli) | GitHub on the command line |
| [`git-lfs`](https://github.com/git-lfs/git-lfs) | Large files in Git |
| [`jj`](https://github.com/jj-vcs/jj) | Jujutsu, a version control system that works with Git |
| [`lazygit`](https://github.com/jesseduffield/lazygit) | Git in a terminal interface |
| [`prek`](https://github.com/j178/prek) | Run Git hooks, from the same settings as `pre-commit` |

### Data and documents

| Name | What it is |
|---|---|
| [`duckdb`](https://github.com/duckdb/duckdb) | SQL database for analysis, which also reads CSV, JSON and Parquet files |
| [`glow`](https://github.com/charmbracelet/glow) | Read Markdown in the terminal |
| [`jq`](https://github.com/jqlang/jq) | Query and transform JSON |
| [`pandoc`](https://github.com/jgm/pandoc) | Convert documents between formats |
| [`typst`](https://github.com/typst/typst) | Typeset documents from markup |
| [`xerj`](https://github.com/xerj-org/xerj) | Search engine for code, documents and logs, with an MCP server for AI agents |
| [`yq`](https://github.com/mikefarah/yq) | Query and change YAML, and also JSON, XML and TOML |

### Languages and packages

| Name | What it is |
|---|---|
| [`bun`](https://github.com/oven-sh/bun) | JavaScript runtime, bundler and package manager |
| [`deno`](https://github.com/denoland/deno) | JavaScript and TypeScript runtime |
| [`dotnet`](https://dotnet.microsoft.com) | .NET SDK, for C#, F# and Visual Basic |
| [`go`](https://go.dev) | The Go programming language |
| [`java`](https://adoptium.net) | Java development kit, Eclipse Temurin |
| [`node`](https://nodejs.org) | Node.js, with `npm` |
| [`pnpm`](https://github.com/pnpm/pnpm) | Fast package manager for JavaScript projects, with `pnpx` |
| [`python`](https://github.com/astral-sh/python-build-standalone) | Python, in the portable builds made by Astral |
| [`rust`](https://www.rust-lang.org) | The Rust programming language, with `cargo`, `rustfmt` and `clippy` |
| [`uv`](https://github.com/astral-sh/uv) | Python packages and projects |
| [`zig`](https://ziglang.org) | The Zig programming language, and a C compiler |

### Build and run

| Name | What it is |
|---|---|
| [`cmake`](https://github.com/Kitware/CMake) | Build system for C, C++ and more, with `ctest` and `cpack` |
| [`hyperfine`](https://github.com/sharkdp/hyperfine) | Measure how long commands take |
| [`just`](https://github.com/casey/just) | Save and run a project's commands |
| [`ninja`](https://github.com/ninja-build/ninja) | A small, fast build system |
| [`watchexec`](https://github.com/watchexec/watchexec) | Run a command when files change |

### Check and format code

| Name | What it is |
|---|---|
| [`actionlint`](https://github.com/rhysd/actionlint) | Find mistakes in GitHub Actions workflows |
| [`ast-grep`](https://github.com/ast-grep/ast-grep) | Search and rewrite code by its structure |
| [`biome`](https://github.com/biomejs/biome) | Format and lint JavaScript, TypeScript, CSS and more |
| [`ruff`](https://github.com/astral-sh/ruff) | Lint and format Python |
| [`shellcheck`](https://github.com/koalaman/shellcheck) | Find mistakes in shell scripts |
| [`shfmt`](https://github.com/mvdan/sh) | Format shell scripts |
| [`ty`](https://github.com/astral-sh/ty) | Check types in Python, with a language server |
| [`zizmor`](https://github.com/zizmorcore/zizmor) | Find security problems in GitHub Actions workflows |

### Containers and network

| Name | What it is |
|---|---|
| [`cloudflared`](https://github.com/cloudflare/cloudflared) | Reach local services through Cloudflare Tunnel |
| [`k9s`](https://github.com/derailed/k9s) | Kubernetes clusters in a terminal interface |
| [`kind`](https://github.com/kubernetes-sigs/kind) | Run local Kubernetes clusters in Docker or Podman |
| [`lazydocker`](https://github.com/jesseduffield/lazydocker) | Docker in a terminal interface |
| [`sbx`](https://github.com/docker/sbx-releases) | Run AI coding agents in small virtual machines, by Docker; proprietary, needs a Docker account, and KVM on Linux |
| [`xh`](https://github.com/ducaale/xh) | Send HTTP requests, with `xhs` for HTTPS |

### Security

| Name | What it is |
|---|---|
| [`age`](https://github.com/FiloSottile/age) | Encrypt files with small keys or passphrases |
| [`gitleaks`](https://github.com/gitleaks/gitleaks) | Find secrets in Git repositories and files |
| [`sops`](https://github.com/getsops/sops) | Edit encrypted files of secrets, with keys from `age`, PGP or the cloud |
| [`trivy`](https://github.com/aquasecurity/trivy) | Find vulnerabilities and misconfigurations in images, files and clusters |

Some tools need a recent `punch`. Run `punch upgrade punch` first if yours is older than:

- 0.6.0, for `sbx`
- 0.5.0, for `xerj`
- 0.3.0, for `bottom`, `cmake`, `fzf`, `jj`, `pandoc`, `sops`, `tealdeer`, `yq` and `zellij`
- 0.2.0, for `helix`, `typst`, `watchexec` and the
  [languages with notes of their own](docs/languages.md)

## Your personal catalogue

Don't see a tool you use? Add it to a catalogue of your own: a folder, or a git
repository, with a short file for each tool. Name it in `~/.punch/punch.toml`:

```toml
[catalogues]
personal = "~/recipes"  # or the URL of a git repository
```

Your tools then install, upgrade and roll back like any other. If you and the curated
list both describe a tool, yours is used. [Add your own tools](docs/your-own-tools.md)
shows how to write the file. If you think everyone should have the tool, see
[what goes in the shared catalogue](docs/catalogue-policy.md).

## How it compares

[mise](https://mise.jdx.dev) and [Homebrew](https://brew.sh) are both excellent, and
both do things that `punch` does not.

| | `punch` | mise | Homebrew |
|---|---|---|---|
| **Best for** | The tools you use every day | Tool versions, environment variables and tasks for each project | Almost any software, with apps and libraries |
| **Choice** | About 60 hand-picked tools, and your own recipes | About 1,000 in its registry, and many more from other sources | Over 8,000 formulae and 7,000 casks |
| **What gets in** | One tool for each job, by written rules | Tools that are already widely used | Software that meets its packaging rules |
| **Who builds it** | The author (Astral, for Python) | Usually the author; some, such as Ruby, are compiled on your machine | Homebrew, for formulae; the author, for most casks |
| **Dependencies** | None: every tool works on its own | Some tools need another, such as Node.js for npm packages | Installed for you |
| **Choosing a version** | Newest, a line such as 22.x, or an exact one | The same, and different for each project | Newest, or a versioned formula where there is one |
| **Undoing an upgrade** | `punch rollback`, even offline | No single command: ask for the older version | No command |
| **Checksums** | Always, for the curated list | Depends on the source and the tool | Always for formulae; a cask can opt out |
| **New machine** | `punch.toml` and `punch sync` | `mise.toml` and `mise install` | `Brewfile` and `brew bundle` |
| **Runs on** | Apple Silicon Macs, Linux with glibc | Macs, Linux and Windows | Macs, Linux, and Windows through WSL 2; Intel Macs are being phased out |

<sup>Checked in December 2026 against the documentation of
[mise](https://mise.jdx.dev/dev-tools/) and [Homebrew](https://docs.brew.sh).</sup>

- Choose **mise** if your projects need different versions of the same tool, or if you
  want it to set environment variables and run tasks.
- Choose **Homebrew** for the widest choice, for apps, or for software with dependencies.
- Choose **`punch`** for a short list that someone has already chosen, straight from the
  authors, with an undo when an upgrade goes wrong.

You don't have to choose. They work side by side: when more than one has a tool, the one
that comes first in your `PATH` runs.

## Everyday commands

```sh
punch                       # see and change your tools, full screen
punch search json           # find a tool by its name or what it does
punch info ripgrep          # all about one tool, installed or not
punch list                  # what you have installed

punch install node          # the newest release; for Node, Java and .NET, the newest long-term support one
punch install node@22       # the newest 22.x
punch install node@22.3.0   # exactly this version, never upgraded

punch outdated              # what an upgrade would change
punch upgrade               # all tools, or name one; punch itself is one of them
punch rollback ripgrep      # back to the previous version, even offline
punch remove ripgrep        # remove a tool
punch sync                  # install what your list asks for
```

Upgrades keep to the version you asked for. In the full-screen view, press `/` to search
the catalogue, then `enter` and `i` to install; `u` upgrades the selected tool, `U` all of
them, `r` returns one to its previous version and `x` removes one, both after asking.
`enter` shows all about the selected tool, and `o` all of what a change printed. `q` quits,
safely at any time: an unfinished upgrade leaves you the version you had.

**Moving to a new machine?** Install `punch`, copy `~/.punch/punch.toml` to the same
place, and run `punch sync`. You get the newest versions that fit what you asked for. If
you keep [recipes of your own](docs/your-own-tools.md) in a folder, copy that first.

**Building a container image?** The same file works there, for CI jobs and dev
containers. See [how to use `punch` in a container image](docs/containers.md).

**Writing a script?** `list`, `search`, `info` and `outdated` take `--json`. See
[what they print](docs/json.md).

`punch help` has every command, and explains how to set up shell completions and man
pages.

## Trust

`punch` compares every download with a known SHA-256 checksum before installing it, or
for an older .NET SDK with the SHA-512 one that Microsoft publishes. That catches files
that were damaged, or swapped after the checksum was recorded. (A
[recipe of your own](docs/your-own-tools.md) may have none to compare with.)

It does not help if the author's own release was already compromised: you are trusting
each tool's author, as you would when downloading it by hand. Python publishes no
portable build, so `python` comes from
[`python-build-standalone`](https://github.com/astral-sh/python-build-standalone), and
you are trusting [Astral](https://astral.sh), who build it, too. Thanks go to them.

From 0.4.0 on, each build of `punch` itself is attested: GitHub records which workflow and
commit built it. `install.sh` compares only checksums, since a new machine may not have
[`gh`](https://cli.github.com). With `gh`, once you ran `gh auth login`, you can verify the
`punch` you installed:

```sh
gh attestation verify ~/.punch/bin/punch --repo glsorre/atomic-punch \
  --signer-workflow glsorre/atomic-punch/.github/workflows/release.yml
```

To verify it before you run it, download the file for your platform from the
[releases](https://github.com/glsorre/atomic-punch/releases) and give its path instead. To
check that it is a certain version too, add `--source-ref refs/tags/v0.4.0`, say.

Everything stays in `~/.punch`, and `punch` never asks for administrator rights.

## Documentation

- [Java, .NET, Rust, Python and Zig](docs/languages.md)
- [Add your own tools](docs/your-own-tools.md)
- [Use `punch` in a container image](docs/containers.md)
- [Use `punch` in scripts](docs/json.md)
- [Troubleshooting and uninstalling](docs/troubleshooting.md)
- [What goes in the shared catalogue](docs/catalogue-policy.md)
- To work on `punch` itself: the [glossary](GLOSSARY.md), the [design decisions](docs/adr)
  and [how to release it](docs/releasing.md)

## Licence

[MIT](LICENSE). Made by Giuseppe Sorrentino, Flatlock studio. Each tool you install has a
licence of its own.
