# Install Python from Astral's python-build-standalone

Python publishes no portable build for macOS or Linux: only source code, and an installer for macOS that needs administrator rights. `punch install python` therefore installs the builds of CPython from Astral's [`python-build-standalone`](https://github.com/astral-sh/python-build-standalone), which are self-contained, and which `uv` uses too. This is the one exception to [ADR 0001](0001-prebuilt-upstream-releases-only.md), made because Python is too widely needed to leave out. It is for Python by name, and no precedent for other software that someone else has built.

The only commands that the Package links are `python3` and `python`. It does not link `pip`, because what a global `pip` installs lives inside the Package and is lost on upgrade. Virtual environments have a `pip` of their own.

## Considered Options

- **No Python**: keeps ADR 0001 without exceptions, but leaves users to get Python elsewhere, or through `uv`, which is a Package.
- **GitHub's API for the releases**, as for other Packages: each release has about 1000 files, and asking for 30 of them timed out. Astral's index in `astral-sh/versions` lists every build with its SHA-256 checksum instead. It is over 20 MB (about 3 MB compressed), but only the publishing job reads it, and clients that are asked for a version outside the published history.

## Consequences

- Users trust Astral for the build, besides Python for the source. The README must credit Astral and say so.
- A Python release is available only once Astral has built it.
- Astral often builds a version again under a newer date, for example to update OpenSSL. `punch` offers each version once, with the newest build, and does not upgrade someone who has an older build of the same version.
- Python's release lines are minor ones such as 3.12, so for Python alone the published history also keeps the newest release of each older minor line.
