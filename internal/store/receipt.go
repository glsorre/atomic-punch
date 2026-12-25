package store

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// receiptName is a file in each version directory that holds the directory's
// fingerprint from when it was installed. It shows whether a Package is still
// intact without downloading it again.
const receiptName = ".punch-receipt"

func writeReceipt(tree, downloadSHA256 string) error {
	print, err := fingerprint(tree, downloadSHA256)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(tree, receiptName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.WriteString(print)
	return err
}

// isIntact reports whether r is on disk just as it was installed, from the same
// download.
func (s Store) isIntact(r Release) bool {
	dir := s.versionDir(r.PackageVersion)
	want, err := os.ReadFile(filepath.Join(dir, receiptName))
	if err != nil {
		return false
	}
	got, err := fingerprint(dir, r.SHA256)
	return err == nil && got == string(want) && checkCommandsRun(dir, r.Commands) == nil
}

// fingerprint is a hash over the download's checksum and the path, mode and
// content of everything in tree but the receipt.
func fingerprint(tree, downloadSHA256 string) (string, error) {
	hash := sha256.New()
	fmt.Fprintln(hash, downloadSHA256)
	err := filepath.WalkDir(tree, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(tree, path)
		if err != nil || name == receiptName {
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
