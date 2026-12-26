package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// What "npm install -g" installs lives outside the Package that has npm, so that
// it survives a change of version: programs in <root>/lib/node_modules, and
// links to their commands and man pages in <root>/bin and <root>/share. All of
// that belongs to npm, and the Store never changes it.

func (s Store) npmGlobalsDir() string { return filepath.Join(s.Root, "lib", "node_modules") }

// setUpNPM makes the npm in the directory npm use the Store's root as its global
// prefix. It does so in npm's built-in configuration, which every other one
// takes precedence over, so the user's own is neither changed nor overruled. The
// prefix must be absolute: if the Store is moved, npm still uses the old place.
func (s Store) setUpNPM(npm string) error {
	if info, err := os.Stat(npm); err != nil || !info.IsDir() {
		return errors.New("the Recipe's npm directory is missing from the Package")
	}
	root, err := filepath.Abs(s.Root)
	if err != nil {
		return err
	}
	prefix, err := json.Marshal(root) // npm reads a quoted value as JSON
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(npm, "npmrc"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(file, "\nprefix = %s\n", prefix) // the last one counts
	return errors.Join(err, file.Close())
}

// HasNPM reports whether the active version of the Package called name provides
// the npm command.
func (s Store) HasNPM(name string) bool {
	_, err := os.Lstat(filepath.Join(s.currentLink(name), commandsDir, "npm"))
	return err == nil
}

// NPMGlobals lists what the user has installed with "npm install -g", in order,
// and the directory that has it.
func (s Store) NPMGlobals() (names []string, dir string, err error) {
	dir = s.npmGlobalsDir()
	entries, err := visibleNames(dir)
	if err != nil {
		return nil, "", err
	}
	for _, name := range entries {
		if !strings.HasPrefix(name, "@") {
			names = append(names, name)
			continue
		}
		scoped, err := visibleNames(filepath.Join(dir, name))
		if err != nil {
			return nil, "", err
		}
		for _, inScope := range scoped {
			names = append(names, name+"/"+inScope)
		}
	}
	return names, dir, nil
}

// visibleNames lists dir without npm's own bookkeeping, whose names start with a
// dot. A missing dir counts as empty.
func visibleNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".") {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// linkedNPMGlobal returns the name of the npm global that the link at path, which
// is in bin or share, leads to.
func (s Store) linkedNPMGlobal(path string) (name string, ok bool) {
	inGlobals, ok := linkedBelow(path, s.npmGlobalsDir())
	if !ok {
		return "", false
	}
	parts := strings.Split(inGlobals, string(filepath.Separator))
	if strings.HasPrefix(parts[0], "@") && len(parts) > 1 {
		return parts[0] + "/" + parts[1], true
	}
	return parts[0], true
}
