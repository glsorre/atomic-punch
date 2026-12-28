# Add your own tools

The [curated list](../README.md#the-curated-list) is small on purpose, but `punch` can
install much more. If a tool's author publishes ready-to-run builds on GitHub, a short
file called a recipe is all `punch` needs. This one is for [hexyl](https://github.com/sharkdp/hexyl), a hex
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
`{version}` in place of the version number. A download can be an archive (`.tar.gz`,
`.tar.bz2`, `.tar.xz` or `.zip`) or the program itself. From `punch` 0.4.0 on, the program
can also be compressed as `.gz` or `.bz2`; `.tar.bz2` needs that version too.

`punch` leaves out versions such as `1.0.0-rc.1`. If they are all that the author
releases, add `prerelease-versions = true` under `[github]`. This needs `punch` 0.5.0.

- What the author marks as a pre-release on GitHub is still left out.
- `1.0.0` counts as newer than `1.0.0-rc.1`, but `1.1.0-rc.1` as newer than both. Remove
  the line once the author has final releases, if you want only those.
- The number needs a dot before it: `rc.10` is newer than `rc.9`, but `rc10` is older than
  `rc9`. A version with a second hyphen, such as `1.0.0-rc-1`, is left out.

Tell `punch` where your recipes are by adding this to `~/.punch/punch.toml`:

```toml
[catalogues]
personal = "~/recipes"
```

Then `punch install hexyl` works. `personal` can also be the URL of a git repository,
which is handy if you use more than one machine. For tools whose command has another
name, or that come with man pages and completions, see the recipes in
[`catalogue/`](../catalogue).

If a recipe uses something that only a recent `punch` understands, and you share it or
use several machines, name the oldest version that will do at the top of the file:

```toml
minimum-punch = "0.5.0"
```

An older `punch` then says which version it needs, and to run `punch upgrade punch`.
Leave it out otherwise: a `punch` before 0.4.0 does not know this line and rejects the
recipe, so the version cannot be lower than that.

With a recipe of your own, the author may publish no checksum. `punch` then warns you,
and remembers the one it saw.

Think everyone should have it? See [what goes in the shared
catalogue](catalogue-policy.md).
