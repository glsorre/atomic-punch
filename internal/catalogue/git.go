package catalogue

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// fetchRecipes returns the Recipes on the default branch of the git repository at
// url. It downloads them only if the branch has moved since kept, if that has a
// commit.
func fetchRecipes(ctx context.Context, url string, kept personalCopy, withoutTerminal bool) (_ personalCopy, err error) {
	// Running git in a directory of its own keeps it from picking up the
	// settings of a repository that the user happens to be in.
	dir, err := os.MkdirTemp("", "punch-catalogue-")
	if err != nil {
		return personalCopy{}, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()

	head, err := git(ctx, dir, withoutTerminal, "ls-remote", "--", url, "HEAD")
	if err != nil {
		return personalCopy{}, err
	}
	commit, _, _ := strings.Cut(head, "\t")
	if commit == "" {
		return personalCopy{}, errors.New("the git repository has no commit on its default branch")
	}
	if commit == kept.Commit {
		return kept, nil
	}
	// No template or hooks: a user's own could run programs or change files.
	const checkout = "checkout"
	_, err = git(ctx, dir, withoutTerminal, "-c", "core.hooksPath="+os.DevNull, "clone", "--quiet", "--depth=1", "--template=", "--", url, checkout)
	if err != nil {
		return personalCopy{}, err
	}
	files, err := readRecipeFiles(filepath.Join(dir, checkout))
	return personalCopy{url, commit, files}, err
}

// repositoryVariables point git to a certain repository. They are set if punch
// runs within a git hook, and must not make git use that repository.
var repositoryVariables = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX", "GIT_NAMESPACE",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_SHALLOW_FILE",
}

// git runs git in dir and returns its output. It cannot ask for a password on the
// terminal, but may get one from the user's credential helper or SSH agent. The
// ssh that it runs can ask, unless withoutTerminal is set.
func git(ctx context.Context, dir string, withoutTerminal bool, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(variable string) bool {
		name, _, _ := strings.Cut(variable, "=")
		return slices.Contains(repositoryVariables, name)
	}), "GIT_TERMINAL_PROMPT=0")
	if withoutTerminal { // ssh finds the terminal unless it is in another session
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second // a child such as ssh may outlive a killed git
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", fmt.Errorf("running git: %w", ctx.Err())
	}
	if message := strings.TrimSpace(stderr.String()); err != nil && message != "" {
		return "", fmt.Errorf("running git: %w: %s", err, message)
	}
	if err != nil {
		return "", fmt.Errorf("running git: %w", err)
	}
	return stdout.String(), nil
}
