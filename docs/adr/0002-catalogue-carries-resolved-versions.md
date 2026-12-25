# The Shared Catalogue carries resolved versions and checksums

A scheduled job in this repository asks each Upstream for its releases and publishes a single file holding every Recipe with its known versions, download links and SHA-256 checksums. Clients fetch that one file instead of querying each Upstream, so checking every Package for updates costs one request and avoids GitHub's limit of 60 unauthenticated API requests per hour.

## Considered Options

- **Recipes only, resolved on the client**: always current and needs no job, but costs one request per Package and quickly exhausts the rate limit.

## Consequences

- New releases appear only after the next scheduled run, and stop appearing if the job breaks.
- Personal Catalogues have no such job, so their Packages are still resolved directly against the Upstream.
- The same applies to exact versions older than the history the published file keeps.
