# What goes in the Shared Catalogue

The Shared Catalogue is a curated, general set of Packages that a command-line developer
setting up a new machine would recognise. It is not meant to have everything: a niche
tool belongs in a [Personal Catalogue](your-own-tools.md). About 60
Packages is a guide to the size, not a limit.

Terms follow the [glossary](../GLOSSARY.md).

A new Package also needs a row in one of the groups of the
[README's list](../README.md#the-curated-list), and the same description, without the
Markdown, in [`descriptions.json`](../catalogue/descriptions.json), for `punch search`.

## To be included

A Package must meet all of these:

- **Prebuilt and self-contained**, as [ADR 0001](adr/0001-prebuilt-upstream-releases-only.md)
  requires. If its main use needs another program to be installed first, such as a
  language runtime, it is not self-contained.
- **Built for every platform**: macOS on Apple Silicon, and Linux on x86-64 and arm64.
  There are no exceptions, so that a Wanted List works on any machine it is copied to.
- **Maintained**: a release in the past 24 months, and a repository that is not archived.
- **Published with a checksum**, by GitHub or on the Upstream's own site.
- **The one choice for its job.** Where several tools do the same job, the Catalogue has
  one, unless they are truly different in kind, as Neovim and Helix are.
- **Not a tool installer.** General ones, such as `mise`, overlap with `punch`. Package
  managers for a language's projects, such as `uv` and `pnpm`, are welcome.
- **Not an AI coding agent.** They release almost daily and usually update themselves,
  while a Package's directory is read-only once installed.

A good candidate that needs new code in `punch`, rather than only a Recipe, goes under
[Later](#later). So does one that fails the
[Recipe checks](../.github/workflows/recipes.yml) on any platform, with the reason.

## To be removed

A Package that stops meeting the bar is reviewed, not removed automatically. A finished
tool can go quiet, and removing it breaks `punch sync` for everyone who has it in their
Wanted List. Remove it only if its repository is archived, it is broken on a platform, or
it has a known security problem that nobody is fixing.

## Later

| Tool | What it waits for |
|---|---|
| `helm`, `kubectl` | Support for the sites that publish their builds, which are not on GitHub Releases |
| `rust-analyzer` | A way to add the standard library's source to `rust`, whose archive has `rust-analyzer` but not that. Without it, `rust-analyzer` reports even `println!` as an error |
| `opentofu` | Asking GitHub for fewer releases at a time: they have about 160 files each, and GitHub sometimes fails to list 100 of them at once |
| `hugo` | A macOS build in an archive, rather than an installer |

## Declined

These were looked at in December 2026. Circumstances change, so a reason that no longer
holds is grounds to look again.

| Tool | Why |
|---|---|
| `eza`, `btop`, `tmux`, `fish` | No usable macOS build in their releases |
| `mkcert`, `dive` | GitHub has no checksum for their releases; `mkcert`'s last one was in 2022 |
| `gleam` | Its usual target needs Erlang |
| `golangci-lint` | It needs Go |
| `mise`, `cargo-binstall` | Tool installers |
| `claude-code`, `codex` | AI coding agents |
| `terraform` | `opentofu` does the same job |
| `gitui` | `lazygit` does the same job |
| `dua`, `gdu`, `duf` | `dust` was chosen for disk use |
| `procs` | `bottom` was chosen for processes |
| `task` | `just` does the same job |
| `micro`, `fresh` | `neovim` and `helix` are enough editors |
| `k3d` | `kind` does the same job |
| `microsandbox` | `sbx` does the same job, and replaced it |

Left out as too niche for a general set: `act`, `bazelisk`, `cosign`, `doggo`, `fx`,
`git-cliff`, `grpcurl`, `gum`, `hadolint`, `hexyl`, `kotlin`, `kubectx`, `kustomize`,
`lefthook`, `miller`, `scc`, `sccache`, `stern`, `stylua`, `tflint`, `tokei`, `vhs`,
`viu` and `yt-dlp`.
