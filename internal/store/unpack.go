package store

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ulikunitz/xz"
)

// unpack turns the downloaded file at source, which the Upstream calls
// fileName, into a directory tree inside the empty directory dir and returns
// the tree's path. A bare executable, which may be compressed as .gz or .bz2, becomes
// a tree holding just that, called packageName.
//
// Everything is written through an os.Root, which refuses paths that lead
// outside dir, whether directly or through a symlink.
func unpack(ctx context.Context, source, fileName, dir, packageName string) (tree string, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if !isArchive(fileName) {
		if err := unpackBare(source, root, packageName, bareDecompressor(fileName)); err != nil {
			return "", fmt.Errorf("unpacking %s: %w", fileName, err)
		}
		return dir, nil
	}
	switch {
	case strings.HasSuffix(fileName, ".tar.gz"), strings.HasSuffix(fileName, ".tgz"):
		err = unpackTar(ctx, source, root, newGzipReader)
	case strings.HasSuffix(fileName, ".tar.bz2"), strings.HasSuffix(fileName, ".tbz2"):
		err = unpackTar(ctx, source, root, newBzip2Reader)
	case strings.HasSuffix(fileName, ".tar.xz"):
		err = unpackTar(ctx, source, root, newXZReader)
	case strings.HasSuffix(fileName, ".zip"):
		err = unpackZip(ctx, source, root)
	default:
		err = errors.New("unsupported archive format")
	}
	if err != nil {
		return "", fmt.Errorf("unpacking %s: %w", fileName, err)
	}
	if tree, err = withoutTopDirectory(dir); err != nil {
		return "", err
	}
	if err := checkSymlinks(tree); err != nil {
		return "", fmt.Errorf("unpacking %s: %w", fileName, err)
	}
	return tree, nil
}

// isArchive reports whether a file of that name is an archive that unpack can unpack.
// A .gz or .bz2 of a single file is none.
func isArchive(fileName string) bool {
	return slices.ContainsFunc([]string{".tar.gz", ".tgz", ".tar.bz2", ".tbz2", ".tar.xz", ".zip"}, func(extension string) bool {
		return strings.HasSuffix(fileName, extension)
	})
}

// addToTree moves the file or directory at source to the path name in tree, where
// there must be nothing yet. No symlink on the way there may lead outside tree.
func addToTree(tree, source, name string) error {
	root, err := os.OpenRoot(tree)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := makeParent(root, name); err != nil {
		return err
	}
	if _, err := root.Lstat(name); err == nil {
		return fmt.Errorf("the Package already has %s", name)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(source, filepath.Join(tree, name))
}

// decompressor returns a reader of the content of file, which may be compressed.
type decompressor func(file io.Reader) (io.Reader, error)

// bareDecompressor returns the decompressor for a bare executable of that name. A .gz
// or .bz2 can consist of several streams, and one that was cut off between two of them
// looks complete. Only the checksum of the file can tell.
func bareDecompressor(fileName string) decompressor {
	switch {
	case strings.HasSuffix(fileName, ".gz"):
		return newGzipReader
	case strings.HasSuffix(fileName, ".bz2"):
		return newBzip2Reader
	default:
		return func(file io.Reader) (io.Reader, error) { return file, nil }
	}
}

func unpackBare(source string, root *os.Root, name string, decompress decompressor) error {
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	content, err := decompress(file)
	if err != nil {
		return err
	}
	return writeFile(root, name, 0o755, content)
}

func unpackTar(ctx context.Context, source string, root *os.Root, decompress decompressor) error {
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	content, err := decompress(file)
	if err != nil {
		return err
	}
	archive := tar.NewReader(unfinished{content})
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		h, err := archive.Next()
		if err == io.EOF {
			// The checksum of the content may come only after the archive's end.
			_, err := io.Copy(io.Discard, content)
			return err
		}
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(path.Clean(h.Name), 0o755)
		case tar.TypeReg:
			err = writeFile(root, h.Name, h.FileInfo().Mode(), archive)
		case tar.TypeSymlink:
			err = writeSymlink(root, h.Name, h.Linkname)
		case tar.TypeLink:
			if err = makeParent(root, h.Name); err == nil {
				err = root.Link(path.Clean(h.Linkname), path.Clean(h.Name))
			}
		case tar.TypeXGlobalHeader: // metadata only
		default:
			err = fmt.Errorf("unsupported file type %q", h.Typeflag)
		}
		if err != nil {
			return fmt.Errorf("%q: %w", h.Name, err)
		}
	}
}

func newGzipReader(file io.Reader) (io.Reader, error) { return gzip.NewReader(file) }

func newBzip2Reader(file io.Reader) (io.Reader, error) { return bzip2.NewReader(file), nil }

// newXZReader decompresses a .xz file. The xz package refuses files that need over
// 128 MiB of memory, and those with filters besides LZMA2, which are rare. It takes a
// file that was cut off between two blocks for a complete one.
func newXZReader(file io.Reader) (io.Reader, error) {
	return xz.NewReader(bufio.NewReader(file)) // it reads single bytes
}

// unfinished reads the content of a tar archive, where the end is an error. A complete
// archive never causes it, since its own end marker comes before that. One that was
// cut off where the compressed format allows an end does.
type unfinished struct{ content io.Reader }

func (u unfinished) Read(buffer []byte) (int, error) {
	n, err := u.content.Read(buffer)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func unpackZip(ctx context.Context, source string, root *os.Root) error {
	archive, err := zip.OpenReader(source)
	if err != nil {
		return err
	}
	defer archive.Close()
	for _, member := range archive.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := unpackZipMember(root, member); err != nil {
			return fmt.Errorf("%q: %w", member.Name, err)
		}
	}
	return nil
}

func unpackZipMember(root *os.Root, member *zip.File) error {
	mode := member.Mode()
	if mode.IsDir() {
		return root.MkdirAll(path.Clean(member.Name), 0o755)
	}
	content, err := member.Open()
	if err != nil {
		return err
	}
	defer content.Close()
	switch mode.Type() {
	case 0:
		return writeFile(root, member.Name, mode, content)
	case fs.ModeSymlink: // a zip keeps the target as the content
		target, err := io.ReadAll(content)
		if err != nil {
			return err
		}
		return writeSymlink(root, member.Name, string(target))
	default:
		return fmt.Errorf("unsupported file type %v", mode.Type())
	}
}

func makeParent(root *os.Root, name string) error {
	return root.MkdirAll(path.Dir(path.Clean(name)), 0o755)
}

// writeFile refuses to replace an earlier entry: an archive that names a file
// twice, or two that differ only in case on macOS, would lose one silently.
func writeFile(root *os.Root, name string, mode fs.FileMode, content io.Reader) error {
	if err := makeParent(root, name); err != nil {
		return err
	}
	// Whatever the archive says, the user can read what they installed.
	file, err := root.OpenFile(path.Clean(name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm()|0o400)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, content)
	return errors.Join(err, file.Close())
}

func writeSymlink(root *os.Root, name, target string) error {
	if err := makeParent(root, name); err != nil {
		return err
	}
	return root.Symlink(target, path.Clean(name))
}

// withoutTopDirectory returns the only directory in dir, or dir itself if it
// holds anything else. Upstreams usually wrap an archive's content in a
// directory named after the version and platform.
func withoutTopDirectory(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	if len(entries) == 1 && entries[0].IsDir() {
		return filepath.Join(dir, entries[0].Name()), nil
	}
	return dir, nil
}

// enterRoot returns the directory called name within tree, for use as a tree of
// its own. No symlink in that directory may lead outside it.
func enterRoot(tree, name string) (string, error) {
	root := filepath.Join(tree, name)
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return "", fmt.Errorf("the Recipe's root is missing: the archive has no directory %s", name)
	}
	return root, checkSymlinks(root)
}

// mergeDirectories moves the contents of the directories in tree that match
// patterns, as in recipe.Recipe.Merge, into the new directory merged. No symlink
// there may lead outside merged.
func mergeDirectories(tree string, patterns []string, merged string) error {
	if err := os.Mkdir(merged, 0o755); err != nil {
		return err
	}
	for _, pattern := range patterns {
		found, err := fs.Glob(os.DirFS(tree), pattern)
		if err != nil {
			return err
		}
		if len(found) != 1 {
			return fmt.Errorf("the Recipe merges %s, which matches %d names in the archive instead of one", pattern, len(found))
		}
		dir := filepath.Join(tree, found[0])
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return fmt.Errorf("the Recipe merges %s, but %s is not a directory", pattern, found[0])
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() {
				continue
			}
			if err := moveInto(merged, dir, entry.Name()); err != nil {
				return fmt.Errorf("merging %s: %w", found[0], err)
			}
		}
	}
	return checkSymlinks(merged)
}

// moveInto moves what is called name in the directory from to the same place in
// the directory to. If both have a directory there, it moves the contents.
func moveInto(to, from, name string) error {
	source, target := filepath.Join(from, name), filepath.Join(to, name)
	there, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return os.Rename(source, target)
	}
	if err != nil {
		return err
	}
	if moving, err := os.Lstat(source); err != nil {
		return err
	} else if !moving.IsDir() || !there.IsDir() {
		return fmt.Errorf("%s is in another merged directory too", name)
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := moveInto(to, from, filepath.Join(name, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// checkSymlinks reports an error if a symlink leads outside tree. It runs once
// everything is in place, because where one leads can depend on another. A link
// to something the archive does not contain is harmless and allowed.
func checkSymlinks(tree string) error {
	root, err := os.OpenRoot(tree)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Type() != fs.ModeSymlink {
			return err
		}
		_, err = root.Stat(name)
		if errors.Is(err, fs.ErrNotExist) {
			// Following it stopped early, so look at the rest of the target too.
			var target string
			target, err = root.Readlink(name)
			if err == nil && !filepath.IsLocal(filepath.Join(filepath.Dir(name), target)) {
				err = errors.New("leads outside the Package")
			}
		}
		if err != nil {
			return fmt.Errorf("symlink %q: %w", name, err)
		}
		return nil
	})
}
