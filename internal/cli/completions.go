package cli

import (
	"context"
	"embed"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glsorre/atomic-punch/internal/catalogue"
	"github.com/glsorre/atomic-punch/internal/recipe"
)

// completionScripts has the script for each shell. All they do is run completeCommand.
//
//go:embed completions
var completionScripts embed.FS

func shellNames() []string {
	var names []string
	for _, shell := range recipe.Shells {
		names = append(names, string(shell))
	}
	return names
}

// printCompletions prints the script that completes punch itself in a shell.
func (a App) printCompletions(shell string) error {
	if !slices.Contains(recipe.Shells, recipe.Shell(shell)) {
		return fmt.Errorf("there are no completions for %q, only for these shells: %s", shell, strings.Join(shellNames(), ", "))
	}
	script, err := completionScripts.ReadFile("completions/punch." + shell)
	if err != nil {
		return err
	}
	_, err = a.Stdout.Write(script)
	return err
}

// completeCommand is what the scripts for the shells run to have the last of its
// arguments completed, which are the words after "punch". It prints a candidate per
// line, which a tab and a description may follow. The shell picks those that match.
const completeCommand = "__complete"

// completion is something to offer to the user.
type completion struct{ text, description string }

var completedCommands = []completion{
	{"install", "Install a Package"},
	{"remove", "Remove a Package"},
	{"upgrade", "Upgrade one or all Packages"},
	{"outdated", "List what upgrade would change"},
	{"rollback", "Return to the previously installed version"},
	{"sync", "Install and upgrade what the Wanted List asks for"},
	{"list", "List installed Packages"},
	{"search", "List available Packages that match"},
	{"info", "Show what is known of a Package"},
	{"completions", "Print the completions for a shell"},
	{"help", "Explain every command"},
}

// complete prints what can stand in place of the last of words. It only reads local
// files, and reports no problems: they would end up in the user's prompt.
func (a App) complete(ctx context.Context, words []string) {
	if len(words) == 0 {
		return
	}
	a.Stderr = io.Discard
	for _, c := range a.completions(ctx, words[:len(words)-1], words[len(words)-1]) {
		if c.description == "" {
			fmt.Fprintln(a.Stdout, c.text)
		} else {
			fmt.Fprintf(a.Stdout, "%s\t%s\n", c.text, c.description)
		}
	}
}

// completions returns what can follow the words before. It is for a flag if the
// current word is the start of one.
func (a App) completions(ctx context.Context, before []string, current string) []completion {
	isFlag := func(word string) bool { return strings.HasPrefix(word, "-") }
	if len(before) == 0 {
		if isFlag(current) {
			return []completion{{"--version", "Show the version of punch itself"}, {"--help", "Explain every command"}}
		}
		return completedCommands
	}
	command := before[0]
	if isFlag(current) {
		return slices.DeleteFunc(flagsOf(command), func(flag completion) bool { return slices.Contains(before, flag.text) })
	}
	if len(slices.DeleteFunc(slices.Clone(before), isFlag)) != 1 {
		return nil // no command that is completed takes a second argument
	}
	switch command {
	case "install", "remove", "upgrade", "rollback", "info":
		if strings.Contains(current, "@") {
			return nil // versions are not completed
		}
		return a.completePackages(ctx, command)
	case "completions":
		var shells []completion
		for _, shell := range shellNames() {
			shells = append(shells, completion{text: shell})
		}
		return shells
	default:
		return nil
	}
}

// completePackages returns the Packages that command would work for. It leaves out
// what cannot be read.
func (a App) completePackages(ctx context.Context, command string) []completion {
	a.refresh = catalogue.RefreshNever
	available, err := a.openRecipes(ctx)
	if err != nil { // the Personal Catalogue may still be of use
		a.addPersonal(ctx, &available)
	}
	var names []string
	if command == "install" || command == "info" {
		names, _ = available.search("")
	}
	if command == "install" {
		names = slices.DeleteFunc(names, func(name string) bool { return !available.mayInstall(name) })
	} else {
		installed, _ := a.installedPackages()
		for _, p := range installed {
			if command != "rollback" || p.previous != "" {
				names = append(names, p.Name)
			}
		}
	}
	slices.Sort(names)
	var packages []completion
	for _, name := range slices.Compact(names) {
		packages = append(packages, completion{name, available.description(name)})
	}
	return packages
}

// flagsOf returns the flags that command takes.
func flagsOf(command string) []completion {
	var flags []completion
	if slices.Contains(refreshingCommands, command) {
		flags = append(flags, completion{refreshFlag, "Refresh the local copy of the Catalogues first"})
	}
	if slices.Contains(jsonCommands, command) {
		flags = append(flags, completion{jsonFlag, "Print JSON for use in scripts"})
	}
	if command == "sync" {
		flags = append(flags, completion{pruneFlag, "Remove Packages that are not on the Wanted List"})
	}
	return flags
}
