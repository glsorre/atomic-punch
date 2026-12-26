# Releasing `punch`

1. Check that CI passes on `master`.
2. Push a tag such as `v1.2.3` for that commit:

   ```sh
   git tag v1.2.3
   git push origin v1.2.3
   ```

The [release workflow](../.github/workflows/release.yml) then runs the tests, builds
`punch` for every platform, publishes the release with its `SHA256SUMS`, and starts
the Shared Catalogue's workflow.

- GitHub caches the published Shared Catalogue for up to 5 minutes. Until that is
  over, `install.sh` may still install the previous version.
- Never move a tag that was released. The Shared Catalogue rejects a file whose
  checksum changed, so release a new version instead.
- A Recipe needs a release that has its files. If you rename the files in
  `catalogue/punch.toml`, publish a release with the new names first, and only then
  push the Recipe to `master`.
- An older `punch` cannot install or upgrade a Package whose Recipe has a key that it
  does not know. If a Recipe needs new code, release that first, and only then push
  the Recipe to `master`. Say in the README which version it needs.
