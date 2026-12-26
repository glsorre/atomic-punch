# Atomic Punch

A per-user package manager for macOS and Linux that installs software exactly as its authors publish it.

## Language

**Upstream**:
The project that authors a piece of software and publishes its prebuilt releases. For Python alone, it is Astral, which builds what Python publishes only as source code.
_Avoid_: Vendor, provider, source

**Package**:
A piece of software published by an Upstream in prebuilt, self-contained form, whether a single executable or a whole directory tree. Only one version of a Package is active at a time.
_Avoid_: Tool, formula, app

**Catalogue**:
A git repository's set of Recipes. There is one Shared Catalogue, maintained by this project, and a user may add a Personal Catalogue of their own. A Package can only be installed if a Catalogue has a Recipe for it.
_Avoid_: Registry, repository, tap, index

**Recipe**:
The Catalogue's description of one Package: where its Upstream publishes releases and which file suits each platform.
_Avoid_: Formula, manifest, definition

**Track**:
The range of versions a user asked a Package to follow: the newest release, a release line such as 22.x, or one exact version. For a Package whose Upstream marks some releases as long-term support (LTS), the newest release means the newest LTS one. Upgrades never leave the Track.
_Avoid_: Pin, constraint, channel

**Rollback**:
Returning a Package to the one version that was installed immediately before the current one.
_Avoid_: Downgrade, revert

**Override**:
A Recipe in the Personal Catalogue that takes precedence over the Shared Catalogue's Recipe for the same Package.
_Avoid_: Shadow, patch

**Wanted List**:
The user's record of which Packages they asked for and the Track of each. It can be copied to another machine.
_Avoid_: Lock file, manifest, config

**Sync**:
Making a machine's installed Packages satisfy the Wanted List, using the newest version within each Track.
_Avoid_: Restore, bundle
