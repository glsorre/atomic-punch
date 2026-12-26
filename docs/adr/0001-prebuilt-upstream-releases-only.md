# Install only prebuilt upstream releases

Atomic Punch installs software only from the self-contained, prebuilt files its Upstream publishes. It never compiles anything and never resolves dependencies between Packages. This keeps the tool small and makes an install little more than a download and an unpack.

## Considered Options

- **Reuse Homebrew's bottles**: a huge catalogue, but it brings dependency graphs, path relocation and coupling to Homebrew.
- **Build from source**: the widest reach, but slow and complex.

## Consequences

Software whose Upstream offers no self-contained build for a supported platform cannot be a Package. This is deliberate, not a gap to be filled. The one exception is Python, which is built by Astral: see [ADR 0003](0003-python-from-python-build-standalone.md).
