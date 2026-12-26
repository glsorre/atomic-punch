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
  one.
- **Upgrade without fear.** Bad release? `punch rollback` brings the previous version
  back, even offline, and upgrades skip the bad one from then on.
- **A new machine in one step.** Copy one small file, run `punch sync`, and your tools
  are back.
- **Your versions, your rules.** Follow the newest release, stay on Node 22, or stick to
  one exact version. Upgrades respect your choice.
- **Verified downloads.** Every tool in the catalogue is checked against its SHA-256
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
| [`atuin`](https://github.com/atuinsh/atuin) | Searchable shell history |
| [`bat`](https://github.com/sharkdp/bat) | `cat` with syntax highlighting |
| [`bun`](https://github.com/oven-sh/bun) | JavaScript runtime, bundler and package manager |
| [`delta`](https://github.com/dandavison/delta) | Readable diffs for Git |
| [`deno`](https://github.com/denoland/deno) | JavaScript and TypeScript runtime |
| [`fd`](https://github.com/sharkdp/fd) | A simpler `find` |
| [`gh`](https://github.com/cli/cli) | GitHub on the command line |
| [`go`](https://go.dev) | The Go programming language |
| [`jq`](https://github.com/jqlang/jq) | Query and transform JSON |
| [`lazygit`](https://github.com/jesseduffield/lazygit) | Git in a terminal interface |
| [`lsd`](https://github.com/lsd-rs/lsd) | `ls` with colours and icons |
| [`neovim`](https://github.com/neovim/neovim) | The Neovim editor, `nvim` |
| [`node`](https://nodejs.org) | Node.js, with `npm` |
| [`ripgrep`](https://github.com/BurntSushi/ripgrep) | Fast search in files, `rg` |
| [`starship`](https://github.com/starship/starship) | A prompt for any shell |
| [`uv`](https://github.com/astral-sh/uv) | Python packages and projects |
| [`zoxide`](https://github.com/ajeetdsouza/zoxide) | A `cd` that remembers where you go |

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
punch install node          # the newest release; for Node, the newest long-term support one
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

`punch` compares every download with a known SHA-256 checksum before installing it.
That catches files that were damaged, or swapped after the checksum was recorded. (With
a recipe of your own, the author may publish no checksum. `punch` then warns you, and
remembers the one it saw.)

It does not help if the author's own release was already compromised: you are trusting
each tool's author, as you would when downloading it by hand.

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
installed with it, and take the `PATH` line out of your startup file. That includes
programs you installed with the `npm install -g` of a `node` from `punch`.

## Add your own tools

If a tool's author publishes ready-to-run builds on GitHub, a short file called a recipe
is all `punch` needs. This one is for [fzf](https://github.com/junegunn/fzf). Save it as
`~/recipes/fzf.toml`:

```toml
[github]
repo = "junegunn/fzf"
tag = "v{version}"

[files]
macos-arm64 = "fzf-{version}-darwin_arm64.tar.gz"
linux-x86_64 = "fzf-{version}-linux_amd64.tar.gz"
linux-arm64 = "fzf-{version}-linux_arm64.tar.gz"
```

`tag` and `files` are what the author calls the release and its downloads, with
`{version}` in place of the version number.

Tell `punch` where your recipes are by adding this to `~/.punch/punch.toml`:

```toml
[catalogues]
personal = "~/recipes"
```

Then `punch install fzf` works. `personal` can also be the URL of a git repository, which
is handy if you use more than one machine. For tools whose command has another name, or
that come with man pages and completions, see the recipes in [`catalogue/`](catalogue).

## Licence

[MIT](LICENSE). Each tool you install has a licence of its own.

To work on `punch` itself, start with the [glossary](GLOSSARY.md), the
[design decisions](docs/adr) and [how to release it](docs/releasing.md).
