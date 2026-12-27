# Java, .NET, Rust, Python and Zig

The languages in the catalogue, and what each needs from you.
They need `punch` 0.2.0 or later. An older one says that it does not understand their
recipes, so upgrade `punch` itself first:

```sh
punch upgrade punch
```

## Java

Set `JAVA_HOME`, which some Java tools need. Add this line to your shell's startup
file. It leads to whichever version is active, so it stays right after an upgrade or a
rollback:

```sh
export JAVA_HOME="$HOME/.punch/packages/java/current"
```

Java 11, 16 and later are available.

## .NET

Set `DOTNET_ROOT`, which programs that you build with .NET need when you start them
directly. `dotnet` itself, and `dotnet run`, work without it. Add this line to your
shell's startup file. It leads to whichever version is active, so it stays right after an
upgrade or a rollback:

```sh
export DOTNET_ROOT="$HOME/.punch/packages/dotnet/current"
```

The versions are those of the SDK, such as 10.0.405, not of the runtime in it. On Linux,
.NET also needs the ICU libraries, which a minimal system may lack.

## Rust

`punch install rust` gives you the stable toolchain for your own machine, with upgrades
and rollbacks like any other tool. If you need nightly builds, or to compile for other
targets, use [`rustup`](https://rustup.rs) instead. Either way, Rust needs a C compiler to
link programs: on a Mac, `xcode-select --install` provides one, and on Linux, install
`gcc`.

Programs that you install with `cargo install` go to `~/.cargo/bin`, outside of `punch`.

## Python

`python` comes from [`python-build-standalone`](https://github.com/astral-sh/python-build-standalone).
Python itself publishes no portable build, so thanks go to [Astral](https://astral.sh), the
makers of `uv`, for these. You get `python3` and `python`. With `~/.punch/bin` at the
start of your `PATH`, as [the installation steps](../README.md#install) set it up, they come before your system's own `python3`.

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
