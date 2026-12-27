package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// metadataDir is what punch adds to each version directory:
//
//	.punch/commands/<command>  link to the command within the Package
//	.punch/share/              man pages and completions, laid out as in <root>/share
//	.punch/origin              the Release's Origin, if it has one
//	.punch/receipt             the directory's fingerprint when it was installed
//
// The receipt shows whether a Package is still intact without downloading it
// again.
const metadataDir = ".punch"

var (
	commandsDir = filepath.Join(metadataDir, "commands")
	shareDir    = filepath.Join(metadataDir, "share")
	originFile  = filepath.Join(metadataDir, "origin")
	receiptFile = filepath.Join(metadataDir, "receipt")
)

// writeMetadata completes the tree of a fetched r, including the setup that its
// Recipe asks for. Nothing in the tree changes after that.
func (s Store) writeMetadata(ctx context.Context, tree string, r Release) error {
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
	if err := s.addShared(ctx, tree, r); err != nil {
		return err
	}
	if r.Origin != "" {
		if err := os.WriteFile(filepath.Join(tree, originFile), []byte(r.Origin), 0o644); err != nil {
			return err
		}
	}
	if r.NPM != "" {
		if err := s.setUpNPM(filepath.Join(tree, r.NPM)); err != nil {
			return fmt.Errorf("setting up npm: %w", err)
		}
	}
	receipt, err := fingerprint(tree, r)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(tree, receiptFile), []byte(receipt), 0o644)
}

// Origin returns the Origin of the Release that p, which must be on disk, was
// installed from.
func (s Store) Origin(p PackageVersion) (string, error) {
	origin, err := os.ReadFile(filepath.Join(s.versionDir(p), originFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(origin), err
}

// Commands lists the commands of p, which must be on disk, in order.
func (s Store) Commands(p PackageVersion) ([]string, error) {
	links, err := os.ReadDir(filepath.Join(s.versionDir(p), commandsDir))
	if err != nil {
		return nil, err
	}
	var commands []string
	for _, link := range links {
		commands = append(commands, link.Name())
	}
	return commands, nil
}

// isIntact reports whether r is on disk just as it was installed, from the same
// Origin and download and with the same instructions from the Recipe.
func (s Store) isIntact(r Release) bool {
	dir := s.versionDir(r.PackageVersion)
	want, err := os.ReadFile(filepath.Join(dir, receiptFile))
	if err != nil {
		return false
	}
	if origin, err := s.Origin(r.PackageVersion); err != nil || origin != r.Origin {
		return false
	}
	got, err := fingerprint(dir, r)
	return err == nil && got == string(want)
}

// fingerprint is a hash over r's checksum and Recipe instructions, and the
// path, mode and content of everything in tree but the receipt.
func fingerprint(tree string, r Release) (string, error) {
	hash := sha256.New()
	fmt.Fprintf(hash, "%s %q %q %q %q\n", r.SHA256, r.Commands, r.Man, r.Completions, r.GenerateCompletions) // maps print in key order
	if r.NPM != "" {                                                                                         // else the receipts from before there was this field stay valid
		fmt.Fprintf(hash, "npm %q\n", r.NPM)
	}
	if r.Root != "" { // as above
		fmt.Fprintf(hash, "root %q\n", r.Root)
	}
	if len(r.Merge) > 0 { // as above
		fmt.Fprintf(hash, "merge %q\n", r.Merge)
	}
	for _, extra := range r.Extra { // as above
		fmt.Fprintf(hash, "extra %q %q %s\n", extra.Path, extra.FileName, extra.SHA256)
	}
	if len(r.CompletionShells) > 0 { // as above
		fmt.Fprintf(hash, "completion-shells %q\n", r.CompletionShells)
	}
	if len(r.GenerateMan) > 0 { // as above
		fmt.Fprintf(hash, "generate-man %q\n", r.GenerateMan)
	}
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
