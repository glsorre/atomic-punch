package store

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// metadataDir is what punch adds to each version directory:
//
//	.punch/commands/<command>  link to the command within the Package
//	.punch/receipt             the directory's fingerprint when it was installed
//
// The receipt shows whether a Package is still intact without downloading it
// again.
const metadataDir = ".punch"

var (
	commandsDir = filepath.Join(metadataDir, "commands")
	receiptFile = filepath.Join(metadataDir, "receipt")
)

func writeMetadata(tree string, r Release) error {
	// This fails if the Package has a file of that name.
	if err := os.Mkdir(filepath.Join(tree, metadataDir), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(tree, commandsDir), 0o755); err != nil {
		return err
	}
	for command, path := range r.Commands {
		target := filepath.Join("..", "..", path)
		if err := os.Symlink(target, filepath.Join(tree, commandsDir, command)); err != nil {
			return err
		}
	}
	receipt, err := fingerprint(tree, r)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(tree, receiptFile), []byte(receipt), 0o644)
}

// isIntact reports whether r is on disk just as it was installed, from the same
// download and with the same commands.
func (s Store) isIntact(r Release) bool {
	dir := s.versionDir(r.PackageVersion)
	want, err := os.ReadFile(filepath.Join(dir, receiptFile))
	if err != nil {
		return false
	}
	got, err := fingerprint(dir, r)
	return err == nil && got == string(want)
}

// fingerprint is a hash over r's checksum and commands, and the path, mode and
// content of everything in tree but the receipt.
func fingerprint(tree string, r Release) (string, error) {
	hash := sha256.New()
	fmt.Fprintf(hash, "%s %q\n", r.SHA256, r.Commands) // maps print in key order
	err := filepath.WalkDir(tree, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(tree, path)
		if err != nil || name == receiptFile {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		var content string
		switch info.Mode().Type() {
		case 0:
			content, err = fileSHA256(path)
		case fs.ModeSymlink:
			content, err = os.Readlink(path)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(hash, "%q %v %q\n", name, info.Mode(), content)
		return nil
	})
	return fmt.Sprintf("%x", hash.Sum(nil)), err
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}
