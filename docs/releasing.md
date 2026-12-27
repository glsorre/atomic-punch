# Releasing `punch`

1. Check that CI passes on `master`.
2. Push a tag such as `v1.2.3` for that commit:

   ```sh
   git tag v1.2.3
   git push origin v1.2.3
   ```

The [release workflow](../.github/workflows/release.yml) then runs the tests, builds
`punch` for every platform, attests the builds, verifies the attestations, publishes the
release with its `SHA256SUMS`, and starts the Shared Catalogue's workflow.

- GitHub caches the published Shared Catalogue for up to 5 minutes. Until that is
  over, `install.sh` may still install the previous version.
- The attestations tie each `punch-*` file to the workflow and commit that built it. The
  README's Trust section says how to verify them: keep its command in step with the
  workflow's.
- If attesting or verifying fails, nothing is published. If the cause was temporary,
  re-run the failed jobs: attesting a file twice does no harm. If the workflow needs a
  fix, you may move the tag to it, since nothing was released.
- If publishing fails while it uploads the files, it can leave a draft release behind.
  Delete the draft before you re-run the job.
- Releases after 0.4.1 are immutable: once one is published, GitHub does not let anyone
  change its files or move its tag. Its title and notes can still be edited.
- If a release is bad, release a new version. Deleting the bad one does not free its tag
  name, which can never be used again. The Shared Catalogue also rejects a file whose
  checksum changed.
- A Recipe needs a release that has its files. If you rename the files in
  `catalogue/punch.toml`, publish a release with the new names first, and only then
  push the Recipe to `master`.
- An older `punch` cannot install or upgrade a Package whose Recipe has a key that it
  does not know. If a Recipe needs new code, release that first, and only then push
  the Recipe to `master`, with that release at its top, before any `[table]`:

  ```toml
  minimum-punch = "0.5.0"
  ```

  An older `punch` then tells the user which version is needed and how to get it.
  - Nothing checks that the release is out. If it is not, users are told to get a
    version that does not exist.
  - Give it only to a Recipe that needs `punch` 0.4.0 or later. Those before 0.4.0 do
    not know the key, and reject a Recipe that they could otherwise use.
  - Also say in the README which version the Recipe needs, for users whose `punch` is
    older than 0.4.0.
  - Never give it to `catalogue/punch.toml`: an older `punch` could not upgrade itself.
- `punch upgrade` does not reinstall a version because its Recipe changed. If a Recipe
  starts to use something new in a release of `punch` itself, as `generate-completions` in
  `catalogue/punch.toml` did for 0.4.0, push it right after that release. Whoever upgraded in
  between gets the change only with the release after it, or with `punch install punch`:
  say so in the release notes.
- Versions of `punch` without the `completions` command can still be installed with a
  Recipe that generates completions. That prints a warning for each shell, which does no
  harm.
