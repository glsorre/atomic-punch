# Atomic Punch

`punch` is a small per-user package manager for macOS and Linux. It installs
command-line software exactly as its authors publish it: it downloads their
prebuilt release, verifies its SHA-256 checksum and unpacks it. It never compiles
anything, resolves dependencies or uses `sudo`.

## Installing

```sh
curl -fsSL https://raw.githubusercontent.com/glsorre/atomic-punch/master/install.sh | sh
```

This works on macOS on Apple Silicon, and on Linux with glibc on x86-64 and arm64.
The script verifies the download, installs `punch` in `~/.punch`, and tells you what
to add to your shell's startup file unless it is there already:

```sh
export PATH="$HOME/.punch/bin:$PATH"
```

`punch` is then a Package like any other, so it also upgrades itself:

```sh
punch upgrade punch
punch rollback punch   # if the new version gives you trouble
```

To uninstall `punch` and everything you installed with it, delete `~/.punch`.

## Commands

| Command | What it does |
|---|---|
| `punch install <name>[@version]` | Install a Package and add it to the Wanted List |
| `punch remove <name>` | Remove a Package, also from the Wanted List |
| `punch upgrade [name]` | Upgrade one or all Packages within their Tracks |
| `punch rollback <name>` | Return to the previously installed version |
| `punch list` | List installed Packages |
| `punch search <text>` | Find Packages that you can install |
| `punch sync [--prune]` | Install and upgrade what the Wanted List asks for; `--prune` removes everything else |
| `punch --version` | Show the version of `punch` itself |

`punch help` has the details, including how to set up man pages and shell completions.

The version sets the Package's Track, which upgrades never leave:

```sh
punch install node          # the newest release, which for Node is the newest LTS one
punch install node@22       # stays within 22.x
punch install node@22.3.0   # never moves
```

The Wanted List is `~/.punch/punch.toml`. To set up another machine, install `punch`
there, copy the file to it and run `punch sync`.

## Adding Packages

`punch` can install what has a Recipe in [`catalogue/`](catalogue). You can add your
own Recipes in a Personal Catalogue; `punch help` explains how.

## Releasing `punch`

Push a tag such as `v1.2.3`. The [release workflow](.github/workflows/release.yml)
builds and publishes `punch` for every platform and then updates the Shared
Catalogue.
