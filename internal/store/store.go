// Package store manages the Packages on disk:
//
//	<root>/punch.toml                  the Wanted List
//	<root>/packages/<name>/<version>/  one directory per version: the active one
//	                                   and at most one previous one
//	<root>/packages/<name>/current     link to the active version
//	                                   (users set JAVA_HOME to it, so it must stay)
//	<root>/packages/<name>/unfinished  link to the earlier version while a switch
//	                                   to another is under way
//	<root>/packages/<name>/incoming    link to the new version during such a switch,
//	                                   if it was not on disk before, or is being
//	                                   replaced in steps
//	<root>/packages/<name>/skipped     names the version that the user rolled back
//	                                   from, if any (see rollback.go)
//	<root>/bin/<command>               link to the active version's command
//	<root>/share/                      links to the active versions' man pages and
//	                                   completions (see share.go)
//	<root>/lib/                        what npm installs globally (see npm.go)
//	<root>/checksums.json              checksums of the files installed so far
//	                                   (see checksums.go)
//	<root>/staging/                    work in progress, emptied by each change
//
// Each version directory has a .punch directory with a link to every command
// (see metadata.go). The links in bin lead there through current, so they are
// the same for every version, wherever it keeps its commands. Links of npm's are
// among them, and lead to lib instead.
//
// A version directory only ever appears complete, and verified if there is a
// checksum for it. It also goes at once, but for the exception below. The current link
// is the only record of which version is active, and switching it switches all
// of a Package's commands, man pages and completions at once. What remains to be
// done after that can be finished later if punch is killed.
//
// overlayfs, which containers use, cannot move a directory that comes from a lower
// layer, such as that of the image. There, a version is deleted or replaced in steps,
// but never while the current link leads to it.
package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/glsorre/atomic-punch/internal/recipe"
	"github.com/glsorre/atomic-punch/internal/wanted"
)

// Store is a directory of installed Packages, normally ~/.punch. It is created
// on demand.
type Store struct {
	Root string
	// Warn tells the user about a problem that does not stop an Install,
	// Upgrade or Remove, which need it set.
	Warn func(message string)
	// WithoutTerminal keeps the Packages' commands that an install runs off the
	// user's terminal.
	WithoutTerminal bool
	// Rename replaces os.Rename for what is installed, if not nil. Tests use it to
	// act like other file systems.
	Rename func(from, to string) error
}

func (s Store) rename(from, to string) error {
	if s.Rename != nil {
		return s.Rename(from, to)
	}
	return os.Rename(from, to)
}

// PackageVersion is one version of a Package.
type PackageVersion struct {
	Name    string
	Version string
}

// Release is a version of a Package as its Upstream publishes it for one
// platform.
type Release struct {
	PackageVersion
	FileName string // tells an archive from a bare executable
	SHA256   string // "" if none is published
	// IsVerified is whether download fails for content that does not match another
	// published checksum, so that a missing SHA256 is no cause for a warning.
	IsVerified bool
	// Source is where the Upstream publishes the file, such as
	// "github.com/acme/demo/v1.0.0". With FileName, it identifies the file.
	Source string
	// Origin is the Upstream if the Recipe is from the Personal Catalogue, or
	// else "". It tells an Override's versions from those that it replaces.
	Origin string
	// Root is the directory in the archive that is the Package, or "" for all of
	// it, as in recipe.Recipe.Roots.
	Root     string
	Merge    []string          // as in recipe.Recipe
	Extra    []ExtraFile       // in order of Path
	Commands map[string]string // each command's path within the Package
	Man      []string          // as in recipe.Recipe, with those for the platform
	// The rest is as in recipe.Recipe.
	Completions         map[string]map[recipe.Shell]string
	GenerateCompletions map[string][]string
	CompletionShells    map[string][]recipe.Shell
	GenerateMan         map[string][]string
	NPM                 string
}

// ExtraFile is another file of a Release, as in recipe.Recipe.ExtraFiles.
type ExtraFile struct {
	Path     string // where it belongs within the Package
	FileName string // tells an archive from any other file
	SHA256   string // "" if none is published

	isRecorded  bool // whether SHA256 comes from the record of checksums
	isFirstSeen bool // whether there is no checksum to compare the file with
}

// extraRelease returns what identifies the download of one of r's extra files.
func (r Release) extraRelease(extra ExtraFile) Release {
	return Release{PackageVersion: r.PackageVersion, FileName: extra.FileName, SHA256: extra.SHA256, Source: r.Source, Origin: r.Origin}
}

// BinDir is the directory that belongs on the user's PATH.
func (s Store) BinDir() string { return filepath.Join(s.Root, "bin") }

func (s Store) packagesDir() string { return filepath.Join(s.Root, "packages") }

func (s Store) stagingDir() string { return filepath.Join(s.Root, "staging") }

func (s Store) packageDir(name string) string { return filepath.Join(s.packagesDir(), name) }

func (s Store) versionDir(p PackageVersion) string {
	return filepath.Join(s.packageDir(p.Name), p.Version)
}

func (s Store) wantedList() wanted.List {
	return wanted.List{Path: filepath.Join(s.Root, "punch.toml")}
}

const currentName = "current"

func (s Store) currentLink(name string) string {
	return filepath.Join(s.packageDir(name), currentName)
}

// Install makes r the active version of its Package and records track in the
// Wanted List. It calls download only if that version is not on disk intact, with
// r.FileName and then that of each extra file. It rejects content that does not
// match the file's SHA256. If that is empty, it records the checksum it sees, which
// later downloads must match, and warns unless r.IsVerified. The version that was active becomes the only previous one kept. On
// failure the active version and the Wanted List stay as they were.
func (s Store) Install(ctx context.Context, r Release, track wanted.Track, download func(fileName string) (io.ReadCloser, error)) error {
	return s.install(ctx, r, download, func() (*wanted.Change, error) {
		return s.wantedList().Set(r.Name, track)
	})
}

// Upgrade is like Install, but leaves the Wanted List alone. It fails if from is
// no longer the active version of r's Package, as Active has it or "" for none,
// or track no longer its Track: the caller chose r for those, before the Store
// was locked.
func (s Store) Upgrade(ctx context.Context, from string, r Release, track wanted.Track, download func(fileName string) (io.ReadCloser, error)) error {
	return s.install(ctx, r, download, func() (*wanted.Change, error) {
		active, err := s.active(r.Name)
		if err != nil {
			return nil, err
		}
		if active != from {
			return nil, errors.New("its active version has changed meanwhile; try again")
		}
		nowTrack, err := s.Track(r.Name)
		if err != nil {
			return nil, err
		}
		if nowTrack != track {
			return nil, errors.New("its Track has changed meanwhile; try again")
		}
		return &wanted.Change{}, nil
	})
}

// install makes r the active version of its Package. It calls prepare both
// before the download and after it, to check that the install may go ahead and
// get the Change to the Wanted List that goes with it, and commits the later one.
func (s Store) install(ctx context.Context, r Release, download func(fileName string) (io.ReadCloser, error), prepare func() (*wanted.Change, error)) error {
	done, err := s.begin()
	if err != nil {
		return err
	}
	defer done()
	s.finishSwitch(r.Name)
	if err := s.checkCommandsAreFree(r); err != nil {
		return err
	}
	// Find out before the download if the Change cannot be made. It is
	// prepared anew after it, since the user may edit the Wanted List meanwhile.
	change, err := prepare()
	if err != nil {
		return err
	}
	change.Discard()

	r, isRecorded, err := s.applyRecord(r)
	if err != nil {
		return err
	}
	r.Extra = slices.Clone(r.Extra)
	for i, extra := range r.Extra {
		recorded, isRecorded, err := s.applyRecord(r.extraRelease(extra))
		if err != nil {
			return err
		}
		r.Extra[i].SHA256, r.Extra[i].isRecorded, r.Extra[i].isFirstSeen = recorded.SHA256, isRecorded, recorded.SHA256 == ""
	}
	var tree string
	if !s.isIntact(r) {
		if tree, err = s.fetch(ctx, r, isRecorded, download); err != nil {
			return err
		}
	}
	if err := s.activate(r, tree, prepare); err != nil {
		return errors.Join(err, s.removeDeadLinks(s.BinDir(), r.Name))
	}
	return nil
}

// Remove deletes every version of the Package called name, its links and its
// Wanted List entry. On failure they all stay as they were.
func (s Store) Remove(name string) error { return s.remove(name, false) }

// Prune is like Remove, but fails if the Package is on the Wanted List: the
// caller chose it before the Store was locked.
func (s Store) Prune(name string) error { return s.remove(name, true) }

func (s Store) remove(name string, onlyUnlisted bool) error {
	if err := recipe.CheckName(name); err != nil {
		return err
	}
	done, err := s.begin()
	if err != nil {
		return err
	}
	defer done()
	if _, err := os.Lstat(s.currentLink(name)); errors.Is(err, fs.ErrNotExist) {
		if listed, err := s.wantedList().Has(name); err == nil && listed {
			return fmt.Errorf("%s is not installed; to stop wanting it, delete its line from %s", name, s.wantedList().Path)
		}
		return fmt.Errorf("%s is not installed", name)
	} else if err != nil {
		return err
	}
	if onlyUnlisted {
		if listed, err := s.wantedList().Has(name); err != nil {
			return err
		} else if listed {
			return errors.New("it was put on the Wanted List meanwhile; try again")
		}
	}
	change, err := s.wantedList().Remove(name)
	if err != nil {
		return err
	}
	defer change.Discard()

	// Moving the files away disables all the links at once. So does moving just the
	// current link, for a file system that cannot move the directory.
	moved, removed := s.packageDir(name), filepath.Join(s.stagingDir(), "removed")
	err = s.rename(moved, removed)
	if errors.Is(err, syscall.EXDEV) {
		moved = s.currentLink(name)
		err = s.rename(moved, removed)
	}
	if err != nil {
		return err
	}
	if err := change.Commit(); err != nil {
		return errors.Join(err, s.rename(removed, moved))
	}
	// The Package is gone, so this is too late to fail.
	for _, linksDir := range []string{s.BinDir(), s.ShareDir()} {
		if err := s.removeDeadLinks(linksDir, name); err != nil {
			s.Warn(fmt.Sprintf("not all links of %s are removed: %v", name, err))
		}
	}
	if err := errors.Join(os.RemoveAll(removed), os.RemoveAll(s.packageDir(name))); err != nil {
		s.Warn(fmt.Sprintf("not all files of %s are deleted: %v", name, err))
	}
	return nil
}

// begin starts a change to the Store, with an empty staging directory. The
// caller must call done at the end.
func (s Store) begin() (done func(), err error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	// A punch that was killed leaves its work behind.
	if err := os.RemoveAll(s.stagingDir()); err != nil {
		return nil, errors.Join(err, unlock())
	}
	if err := os.Mkdir(s.stagingDir(), 0o755); err != nil {
		return nil, errors.Join(err, unlock())
	}
	return func() {
		os.RemoveAll(s.stagingDir())
		unlock()
	}, nil
}

// lock keeps other punch processes from changing the Store. The system releases
// it if this process dies.
func (s Store) lock() (unlock func() error, err error) {
	if err := os.MkdirAll(s.Root, 0o755); err != nil {
		return nil, err
	}
	dir, err := os.Open(s.Root)
	if err != nil {
		return nil, err
	}
	err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		err = errors.New("another punch is changing your Packages; try again when it is done")
	}
	if err != nil {
		return nil, errors.Join(err, dir.Close())
	}
	return func() error {
		// Closing it is not enough: a program that is just being started has a copy.
		return errors.Join(syscall.Flock(int(dir.Fd()), syscall.LOCK_UN), dir.Close())
	}, nil
}

// fetch downloads r and unpacks it in the staging directory. The tree it returns
// is complete, and verified if r has a checksum or IsVerified. So are its extra
// files. It records each checksum that does not come from the record, as
// isRecorded says of r's own.
func (s Store) fetch(ctx context.Context, r Release, isRecorded bool, download func(fileName string) (io.ReadCloser, error)) (tree string, err error) {
	file := filepath.Join(s.stagingDir(), "download")
	isFirstSeen := r.SHA256 == ""
	if r.SHA256, err = s.saveVerified(r, r.Name+" "+r.Version, isRecorded, file, download); err != nil {
		return "", err
	}

	unpacked := filepath.Join(s.stagingDir(), "unpacked")
	if err := os.Mkdir(unpacked, 0o755); err != nil {
		return "", err
	}
	tree, err = unpack(ctx, file, r.FileName, unpacked, r.Name)
	if err != nil {
		return "", err
	}
	if r.Root != "" {
		if tree, err = enterRoot(tree, r.Root); err != nil {
			return "", fmt.Errorf("unpacking %s: %w", r.FileName, err)
		}
	}
	if len(r.Merge) > 0 {
		merged := filepath.Join(s.stagingDir(), "merged")
		if err := mergeDirectories(tree, r.Merge, merged); err != nil {
			return "", fmt.Errorf("unpacking %s: %w", r.FileName, err)
		}
		tree = merged
	}
	for i, extra := range r.Extra {
		if r.Extra[i].SHA256, err = s.addExtra(ctx, tree, r, extra, download); err != nil {
			return "", fmt.Errorf("adding %s: %w", extra.FileName, err)
		}
	}
	if len(r.Extra) > 0 { // where a symlink leads may depend on them
		if err := checkSymlinks(tree); err != nil {
			return "", fmt.Errorf("adding the extra files: %w", err)
		}
	}
	if err := checkCommandsRun(tree, r.Commands); err != nil {
		return "", err
	}
	if err := s.writeMetadata(ctx, tree, r); err != nil {
		return "", err
	}
	if !isRecorded { // only now is it certain that the file is of any use
		if err := s.recordChecksum(r, !isFirstSeen || r.IsVerified); err != nil {
			return "", err
		}
	}
	for _, extra := range r.Extra {
		if extra.isRecorded {
			continue
		}
		if err := s.recordChecksum(r.extraRelease(extra), !extra.isFirstSeen); err != nil {
			return "", err
		}
	}
	return tree, nil
}

// saveVerified downloads r's file to path and returns its checksum, which must be
// r.SHA256 if there is one. The user is told about a file without one as subject.
func (s Store) saveVerified(r Release, subject string, isRecorded bool, path string, download func(fileName string) (io.ReadCloser, error)) (sha256 string, err error) {
	content, err := download(r.FileName)
	if err != nil {
		return "", err
	}
	defer content.Close()
	got, err := save(path, content)
	if err != nil {
		return "", err
	}
	switch {
	case r.SHA256 == "":
		if !r.IsVerified {
			s.Warn(fmt.Sprintf("%s cannot be verified, since its Upstream publishes no SHA-256 checksum. Later downloads must match the one seen now, %s", subject, got))
		}
	case got != r.SHA256 && isRecorded:
		return "", s.mismatchWithRecord(r, r.SHA256, "the downloaded file has "+got)
	case got != r.SHA256:
		return "", fmt.Errorf("checksum mismatch: expected SHA-256 %s, downloaded file has %s", r.SHA256, got)
	}
	return got, nil
}

// addExtra downloads one of r's extra files, puts it into tree and returns its
// checksum.
func (s Store) addExtra(ctx context.Context, tree string, r Release, extra ExtraFile, download func(fileName string) (io.ReadCloser, error)) (sha256 string, err error) {
	dir, err := os.MkdirTemp(s.stagingDir(), "extra-")
	if err != nil {
		return "", err
	}
	added := filepath.Join(dir, "download")
	subject := fmt.Sprintf("%s %s's file %s", r.Name, r.Version, extra.FileName)
	sha256, err = s.saveVerified(r.extraRelease(extra), subject, extra.isRecorded, added, download)
	if err != nil {
		return "", err
	}
	if isArchive(extra.FileName) {
		unpacked := filepath.Join(dir, "unpacked")
		if err := os.Mkdir(unpacked, 0o755); err != nil {
			return "", err
		}
		if added, err = unpack(ctx, added, extra.FileName, unpacked, r.Name); err != nil {
			return "", err
		}
	}
	return sha256, addToTree(tree, added, extra.Path)
}

// place moves a fetched tree to where p belongs. A copy that is there already
// is moved away, so that it is never half deleted while active, and undo brings
// it back. If that takes steps, p is not active until the caller makes it so, and may
// have an incoming link, which the caller must delete.
func (s Store) place(tree string, p PackageVersion) (undo func() error, err error) {
	dir := s.versionDir(p)
	replaced := filepath.Join(s.stagingDir(), "replaced")
	restore := func() error { return s.rename(replaced, dir) }
	err = s.rename(dir, replaced)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		restore = func() error { return nil }
	case errors.Is(err, syscall.EXDEV):
		if restore, err = s.moveAwayInSteps(p, replaced); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	}
	if err := s.rename(tree, dir); err != nil {
		return nil, errors.Join(err, restore())
	}
	return func() error {
		if err := s.rename(dir, filepath.Join(s.stagingDir(), "undone")); err != nil {
			return err
		}
		return restore()
	}, nil
}

// moveAwayInSteps moves p's directory to the path to, for a file system that cannot
// do so at once. If punch is killed meanwhile, p is not active, and is replaced or
// deleted later.
func (s Store) moveAwayInSteps(p PackageVersion, to string) (restore func() error, err error) {
	current := s.currentLink(p.Name)
	active, err := os.Readlink(current)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	reactivate := func() error { return nil }
	if active == p.Version {
		deactivated := filepath.Join(s.stagingDir(), "deactivated")
		if err := s.rename(current, deactivated); err != nil {
			return nil, err
		}
		reactivate = func() error { return s.rename(deactivated, current) }
	} else if err := s.link(p.Version, s.incomingLink(p.Name)); err != nil {
		return nil, err // without the link, p would pass for the previous version
	}
	dir := s.versionDir(p)
	if err := s.move(dir, to); err != nil {
		return nil, errors.Join(err, reactivate())
	}
	return func() error {
		if err := s.rename(to, dir); err != nil {
			return err
		}
		return reactivate()
	}, nil
}

// move is like rename, but moves the content of a directory one by one if the file
// system refuses to rename it, as overlayfs does for one from a lower layer. On failure
// it moves everything back.
func (s Store) move(from, to string) error {
	renameErr := s.rename(from, to)
	if !errors.Is(renameErr, syscall.EXDEV) {
		return renameErr
	}
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return renameErr
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	if err := os.Mkdir(to, 0o700); err != nil {
		return err
	}
	moved := 0
	for _, entry := range entries {
		if err = s.move(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())); err != nil {
			break
		}
		moved++
	}
	if err == nil {
		err = os.Chmod(to, info.Mode())
	}
	if err == nil {
		err = os.Remove(from)
	}
	if err == nil {
		return nil
	}
	for _, entry := range entries[:moved] {
		err = errors.Join(err, s.rename(filepath.Join(to, entry.Name()), filepath.Join(from, entry.Name())))
	}
	return errors.Join(err, os.Remove(to))
}

// save writes content to path and returns its SHA-256.
func save(path string, content io.Reader) (string, error) {
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(file, hash), content)
	if err := errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func checkCommandsRun(tree string, commands map[string]string) error {
	for _, command := range slices.Sorted(maps.Keys(commands)) {
		path := commands[command]
		info, err := os.Stat(filepath.Join(tree, path))
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the Recipe's %s command is missing: the Package has no %s", command, path)
		}
		if err != nil {
			return err
		}
		if !isExecutable(info) {
			return fmt.Errorf("the Recipe's %s command cannot run: %s is not an executable file", command, path)
		}
	}
	return nil
}

func isExecutable(info fs.FileInfo) bool {
	return info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

// activate makes r the version that its Package's commands run, and commits the
// Change from prepare. If r is not on disk yet, tree is what fetch returned for
// it. Until the current link is switched, the earlier version's commands
// work as before, and links for commands that only r has lead nowhere.
func (s Store) activate(r Release, tree string, prepare func() (*wanted.Change, error)) error {
	if err := os.MkdirAll(s.BinDir(), 0o755); err != nil {
		return err
	}
	for command := range r.Commands {
		if err := s.link(commandTarget(r.Name, command), filepath.Join(s.BinDir(), command)); err != nil {
			return err
		}
	}
	change, err := prepare()
	if err != nil {
		return err
	}
	defer change.Discard()
	current := s.currentLink(r.Name)
	previous, err := os.Readlink(current)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if err := os.MkdirAll(s.packageDir(r.Name), 0o755); err != nil {
		return err
	}
	unfinished := s.unfinishedLink(r.Name)
	earlier := previous
	if earlier == "" {
		earlier = noVersion
		// If punch was killed while it replaced the active version in steps, this
		// continues that, and the previous version stays the previous one.
		if replaced, err := os.Readlink(unfinished); err == nil && replaced == r.Version {
			earlier = replaced
		}
	}
	if err := s.link(earlier, unfinished); err != nil {
		return err
	}
	defer os.Remove(unfinished) // if it fails; finishSwitch does so otherwise

	undo := func() error { return nil }
	if tree != "" {
		incoming := s.incomingLink(r.Name) // place may make it too
		defer os.Remove(incoming)          // as above
		if _, err := os.Lstat(s.versionDir(r.PackageVersion)); errors.Is(err, fs.ErrNotExist) {
			if err := s.link(r.Version, incoming); err != nil {
				return err
			}
		}
		if undo, err = s.place(tree, r.PackageVersion); err != nil {
			return err
		}
	}
	if err := s.link(r.Version, current); err != nil {
		return errors.Join(err, undo())
	}
	if err := change.Commit(); err != nil {
		if previous == "" {
			return errors.Join(err, os.Remove(current), undo())
		}
		return errors.Join(err, s.link(previous, current), undo())
	}

	s.finishSwitch(r.Name)
	return nil
}

// noVersion is where an unfinished link leads if no version was active before.
const noVersion = "."

func (s Store) unfinishedLink(name string) string {
	return filepath.Join(s.packageDir(name), "unfinished")
}

func (s Store) incomingLink(name string) string {
	return filepath.Join(s.packageDir(name), "incoming")
}

// FinishSwitch does what is left to do for the Package called name if punch was
// killed while switching its version.
func (s Store) FinishSwitch(name string) error {
	if _, err := os.Lstat(s.unfinishedLink(name)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	done, err := s.begin()
	if err != nil {
		return err
	}
	defer done()
	s.finishSwitch(name)
	return nil
}

// finishSwitch cleans up after the current link of the Package called name was
// switched, if that is still to be done. It also drops the skip of a version
// that is active. The new version is active already, so this is too late to fail.
func (s Store) finishSwitch(name string) {
	active, err := os.Readlink(s.currentLink(name))
	if err != nil {
		return // not installed, or killed before the first version became active
	}
	skipped, err := s.Skipped(name)
	if err == nil && skipped == active {
		// It was installed again, or punch was killed before a Rollback's switch.
		err = os.Remove(s.skippedLink(name))
	}
	if err != nil {
		s.Warn(fmt.Sprintf("upgrades of %s may skip a version wrongly: %v", name, err))
	}
	earlier, err := os.Readlink(s.unfinishedLink(name))
	if err != nil {
		return
	}
	if earlier == noVersion {
		os.Remove(s.skippedLink(name)) // left by a remove that was killed
	}
	if err := s.removeDeadLinks(s.BinDir(), name); err != nil {
		s.Warn(fmt.Sprintf("not all commands that %s no longer has are removed: %v", name, err))
	}
	if err := s.linkShared(PackageVersion{Name: name, Version: active}); err != nil {
		s.Warn(fmt.Sprintf("not all man pages and completions of %s are linked: %v", name, err))
	}
	// They are the same if the active version was installed again, or punch was
	// killed before the switch.
	if earlier != active {
		keep := []string{active}
		if earlier != skipped { // else this was a Rollback
			keep = append(keep, earlier)
		}
		if err := s.discardVersionsExcept(name, keep...); err != nil {
			s.Warn(fmt.Sprintf("not all old versions of %s are deleted: %v", name, err))
		}
	}
	// A version that did not become active must not pass for the previous one.
	if incoming, err := os.Readlink(s.incomingLink(name)); err == nil && incoming != active {
		err := s.discard(s.versionDir(PackageVersion{Name: name, Version: incoming}))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.Warn(fmt.Sprintf("%s %s, which was not fully installed, is not deleted: %v", name, incoming, err))
		}
	}
	os.Remove(s.incomingLink(name))
	os.Remove(s.unfinishedLink(name))
}

// discardVersionsExcept deletes all but the given versions of a Package.
func (s Store) discardVersionsExcept(name string, keep ...string) error {
	dir := s.packageDir(name)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || slices.Contains(keep, entry.Name()) {
			continue
		}
		if err := s.discard(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// discard deletes the directory of a version that is not active. If possible, it moves
// it away first, so that it is never half deleted where it was. overlayfs refuses that
// for one from a lower layer; if punch is killed then, finishSwitch does the rest later.
func (s Store) discard(dir string) error {
	discarded := filepath.Join(s.stagingDir(), "discarded")
	err := s.rename(dir, discarded)
	if errors.Is(err, syscall.EXDEV) {
		return os.RemoveAll(dir)
	}
	if err != nil {
		return err
	}
	return os.RemoveAll(discarded)
}

// link makes path a symlink to target, replacing any earlier link in one step.
func (s Store) link(target, path string) error {
	staged := filepath.Join(s.stagingDir(), "link")
	if err := os.Symlink(target, staged); err != nil {
		return err
	}
	if err := s.rename(staged, path); err != nil {
		return errors.Join(err, os.Remove(staged)) // it would block the next link
	}
	return nil
}

// removeDeadLinks removes the links in dir, which is bin or share, to what the
// Package called name no longer provides.
func (s Store) removeDeadLinks(dir, name string) error {
	return walkFiles(dir, func(path string) error {
		if owner, ok := s.linkedPackage(path); !ok || owner != name || isProvided(path) {
			return nil
		}
		return os.Remove(path)
	})
}

// checkCommandsAreFree reports an error if another Package, or something that
// this Store did not install, occupies one of r's commands.
func (s Store) checkCommandsAreFree(r Release) error {
	for _, command := range slices.Sorted(maps.Keys(r.Commands)) {
		if err := s.checkIsFree(filepath.Join(s.BinDir(), command), "command "+command, r.Name); err != nil {
			return err
		}
	}
	return nil
}

// checkIsFree reports an error if the Package called name must not put a link
// at path, which holds what the text calls subject.
func (s Store) checkIsFree(path, subject, name string) error {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if global, ok := s.linkedNPMGlobal(path); ok {
		if isProvided(path) {
			return fmt.Errorf("the %s already belongs to npm, which installed it with %s; to give it up, run npm uninstall -g %s, or delete %s if npm does not work",
				subject, global, global, filepath.Join(s.npmGlobalsDir(), global))
		}
		return nil
	}
	owner, ok := s.linkedPackage(path)
	if !ok {
		return fmt.Errorf("%s exists but was not installed by punch; move it away first", path)
	}
	if owner != name && isProvided(path) {
		return fmt.Errorf("the %s already belongs to the Package %s", subject, owner)
	}
	return nil
}

// isProvided reports whether the Package's active version or npm global that path
// links to still has what the link is for, even if damaged. The link alone proves
// nothing: it may be left from an install that did not finish or a Package
// whose files are gone.
func isProvided(path string) bool {
	target, err := os.Readlink(path)
	if err != nil {
		return false
	}
	_, err = os.Lstat(filepath.Join(filepath.Dir(path), target))
	return err == nil
}

// commandTarget is where the link in bin for a command leads. Like every
// target it is relative, so that the Store can be moved.
func commandTarget(name, command string) string {
	return filepath.Join("..", "packages", name, currentName, commandsDir, command)
}

// linkedPackage returns the name of the Package that the link at path, which is
// in bin or share, leads to.
func (s Store) linkedPackage(path string) (name string, ok bool) {
	inPackages, ok := linkedBelow(path, s.packagesDir())
	if !ok {
		return "", false
	}
	name, _, ok = strings.Cut(inPackages, string(filepath.Separator))
	return name, ok
}

// linkedBelow returns where below dir the link at path leads, if it does.
func linkedBelow(path, dir string) (below string, ok bool) {
	target, err := os.Readlink(path)
	if err != nil || filepath.IsAbs(target) {
		return "", false
	}
	return strings.CutPrefix(filepath.Join(filepath.Dir(path), target), dir+string(filepath.Separator))
}

// Track returns the Track that the Wanted List has for the Package called name.
func (s Store) Track(name string) (wanted.Track, error) { return s.wantedList().Track(name) }

// IsWanted reports whether the Package called name is on the Wanted List.
func (s Store) IsWanted(name string) (bool, error) { return s.wantedList().Has(name) }

// Wanted lists the names on the Wanted List, in order. They may be invalid.
func (s Store) Wanted() ([]string, error) { return s.wantedList().Names() }

// Active lists the active version of each Package, by name. A Package whose
// files are gone from disk does not count.
func (s Store) Active() ([]PackageVersion, error) {
	entries, err := os.ReadDir(s.packagesDir())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var active []PackageVersion
	for _, entry := range entries {
		if version, err := s.active(entry.Name()); err == nil && version != "" {
			active = append(active, PackageVersion{Name: entry.Name(), Version: version})
		}
	}
	return active, nil
}

// active returns the active version of the Package called name, or "" if it was
// never fully installed or its files are gone.
func (s Store) active(name string) (string, error) {
	link := s.currentLink(name)
	version, err := os.Readlink(link)
	if err == nil {
		_, err = os.Stat(link)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return version, nil
}

// PersonalCatalogue returns where the user's Personal Catalogue is, or "" if they
// have none.
func (s Store) PersonalCatalogue() (location string, err error) {
	return s.wantedList().PersonalCatalogue()
}

// WantedPath is the file with the Wanted List and the user's settings.
func (s Store) WantedPath() string { return s.wantedList().Path }
