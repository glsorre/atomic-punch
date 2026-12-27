# Use `punch` in a container image

`punch` suits images for CI jobs and dev containers: you list the tools you want, and get
the authors' own builds, without looking for them in `apt`. There is no ready-made image,
because it takes only a few lines to make your own.

Copy the [`Dockerfile`](../examples/container/Dockerfile) and
[`punch.toml`](../examples/container/punch.toml) from `examples/container`, list your tools
in `punch.toml`, and build:

```sh
docker build -t my-tools .
docker run --rm -it my-tools
```

`punch.toml` has the same format as the one in your own `~/.punch`. For a tool or two, you
can leave it out, and replace the last two lines of the `Dockerfile` with one of these for
each tool:

```dockerfile
RUN punch install ripgrep
```

The base image must have glibc, as Debian and Ubuntu do. Alpine does not.

## Tools that need more

Most tools run on Debian's slim image as they are. These need packages of Debian's, which
you can add to the `apt-get install` line:

| Tool | Debian packages |
|---|---|
| `cmake` | `gcc libc6-dev make`, or another compiler and build tool |
| `dotnet` | `libicu76` |
| `git-lfs`, `lazygit` | `git` |
| `node` 26 | `libatomic1` |
| `rust` | `gcc libc6-dev` |

`libicu76` is the name in Debian 13 (trixie), and is different in other versions.

## Getting updates

Docker keeps the result of `punch sync` until `punch.toml` or a line above it changes. So
`"latest"` means the newest release when the image was built. To get newer ones, build it
again from scratch:

```sh
docker build --pull --no-cache -t my-tools .
```

For a build that must always give the same tools, write full versions in `punch.toml`,
such as `node = "24.3.0"`. The `punch` that `install.sh` installs is always the newest.

## Without root

`punch` installs into the home directory of the user that runs it, so switch to that user
first. Replace everything after the `apt-get` lines with:

```dockerfile
RUN useradd --create-home --shell /bin/bash dev
USER dev
ENV PATH=/home/dev/.punch/bin:$PATH
RUN curl -fsSL -o /tmp/install.sh https://raw.githubusercontent.com/glsorre/atomic-punch/master/install.sh \
	&& sh /tmp/install.sh \
	&& rm /tmp/install.sh

COPY --chown=dev punch.toml /home/dev/.punch/punch.toml
RUN punch sync
```

## In GitHub Actions

Install your tools when you build the image, not in the steps of a job. GitHub gives a job
that runs in a container another home directory. The tools in the image still work, but
`punch` itself looks in the new home directory, and finds nothing installed there.
