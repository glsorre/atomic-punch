package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/glsorre/atomic-punch/internal/recipe"
)

// Man pages and completions live under <root>/share, in the places where man
// and each shell look for them below a "share" directory. Each version
// directory has the same layout in .punch/share, and the links in <root>/share
// lead there through current.
//
// They are extras: a problem with one is a warning and never fails an install.

// ShareDir is the directory that man and the shells must be told about.
func (s Store) ShareDir() string { return filepath.Join(s.Root, "share") }

// manPath is where in a share directory the man page in file belongs.
func manPath(file string) string {
	name := filepath.Base(file)
	section := filepath.Ext(name)
	if section == ".gz" {
		section = filepath.Ext(name[:len(name)-len(section)])
	}
	return filepath.Join("man", "man"+section[1:], name)
}

// completionPath is where in a share directory a command's completions belong.
func completionPath(command string, shell recipe.Shell) string {
	switch shell {
	case recipe.Bash:
		return filepath.Join("bash-completion", "completions", command)
	case recipe.Zsh:
		return filepath.Join("zsh", "site-functions", "_"+command)
	case recipe.Fish:
		return filepath.Join("fish", "vendor_completions.d", command+".fish")
	default:
		panic("unknown shell " + shell)
	}
}

// addShared fills the .punch/share directory of a Package unpacked in tree,
// whose .punch/commands must be complete. It may run the Package's commands, so
// the download must be verified. The only error is that of ctx.
func (s Store) addShared(ctx context.Context, tree string, r Release) error {
	for _, pattern := range r.Man {
		pages, err := fs.Glob(os.DirFS(tree), pattern)
		if err == nil && len(pages) == 0 {
			err = errors.New("the Package has no such file")
		}
		if err != nil {
			s.Warn(fmt.Sprintf("no man pages from %s: %v", pattern, err))
		}
		for _, page := range pages {
			if err := shareBundled(tree, page, manPath(page)); err != nil {
				s.Warn(fmt.Sprintf("skipping the man page %s: %v", page, err))
			}
		}
	}
	for _, command := range slices.Sorted(maps.Keys(r.Completions)) {
		for _, shell := range slices.Sorted(maps.Keys(r.Completions[command])) {
			file := r.Completions[command][shell]
			if err := shareBundled(tree, file, completionPath(command, shell)); err != nil {
				s.Warn(fmt.Sprintf("no %s completions for %s: %v", shell, command, err))
			}
		}
	}
	for _, command := range slices.Sorted(maps.Keys(r.GenerateCompletions)) {
		for _, shell := range recipe.Shells {
			err := s.generateCompletions(ctx, tree, command, r.GenerateCompletions[command], shell)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				s.Warn(fmt.Sprintf("no %s completions for %s: %v", shell, command, err))
			}
		}
	}
	return nil
}

// generateTimeout is generous because a system may scan a program when it first
// runs.
const generateTimeout = 30 * time.Second

// generateCompletions runs one of the Package's commands, without a shell, and
// keeps what it prints in .punch/share.
func (s Store) generateCompletions(ctx context.Context, tree, command string, args []string, shell recipe.Shell) error {
	program, err := filepath.Abs(filepath.Join(tree, commandsDir, command))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, generateTimeout)
	defer cancel()
	expanded := make([]string, len(args))
	for i, arg := range args {
		expanded[i] = strings.ReplaceAll(arg, recipe.ShellPlaceholder, string(shell))
	}
	run := exec.CommandContext(ctx, program, expanded...)
	run.Dir = s.stagingDir()    // not wherever the user happens to be
	run.WaitDelay = time.Second // for children that outlive it
	if s.WithoutTerminal {      // it finds the terminal unless it is in another session
		run.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
	output, err := run.Output()
	if ctx.Err() != nil {
		return fmt.Errorf("generating them took longer than %v", generateTimeout)
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		message, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), "\n")
		return fmt.Errorf("generating them failed: %w: %s", err, message)
	}
	if err != nil {
		return fmt.Errorf("generating them failed: %w", err)
	}
	if len(output) == 0 {
		return errors.New("generating them printed nothing")
	}
	file := filepath.Join(tree, shareDir, completionPath(command, shell))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, output, 0o644)
}

// shareBundled links a file of the Package into its .punch/share directory.
func shareBundled(tree, file, sharedPath string) error {
	info, err := os.Stat(filepath.Join(tree, file))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the Package has no %s", file)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", file)
	}
	link := filepath.Join(tree, shareDir, sharedPath)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	target, err := filepath.Rel(filepath.Dir(link), filepath.Join(tree, file))
	if err != nil {
		return err
	}
	return os.Symlink(target, link)
}

// linkShared makes <root>/share offer what p, now the active version of its
// Package, has in .punch/share, and nothing else of that Package.
func (s Store) linkShared(p PackageVersion) error {
	provided := filepath.Join(s.versionDir(p), shareDir)
	err := walkFiles(provided, func(path string) error {
		sharedPath, err := filepath.Rel(provided, path)
		if err != nil {
			return err
		}
		link := filepath.Join(s.ShareDir(), sharedPath)
		if err := s.checkIsFree(link, "file "+link, p.Name); err != nil {
			s.Warn(fmt.Sprintf("not linking %s: %v", filepath.Base(link), err))
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			return err
		}
		target, err := filepath.Rel(filepath.Dir(link), filepath.Join(s.currentLink(p.Name), shareDir, sharedPath))
		if err != nil {
			return err
		}
		return s.link(target, link)
	})
	if err != nil {
		return err
	}
	return s.removeDeadLinks(s.ShareDir(), p.Name)
}

// walkFiles calls visit for everything below dir that is not a directory. A
// missing dir counts as empty.
func walkFiles(dir string, visit func(path string) error) error {
	return filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if path == dir && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || entry.IsDir() {
			return err
		}
		return visit(path)
	})
}
