package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// This is the part of the full-screen view that changes Packages. Each change is
// one of punch's commands, run by the view's worker.

// change is a command that the user has started from the view.
type change struct {
	doing    string // such as "upgrading demo"
	name     string // of the Package that it is for, or "" for all
	printed  string // what the command has printed so far
	download downloadProgress
	isDone   bool
	err      error // why it failed, if it is done
}

// isChanging reports whether a change is under way. Another must wait for it.
func (m viewModel) isChanging() bool { return m.change != nil && !m.change.isDone }

func (m *viewModel) startChange(doing, name string, command func(context.Context, App) error) {
	m.change = &change{doing: doing, name: name}
	m.worker.startChange(command)
}

// endChange updates the list after a change. The selected Package stays selected.
func (m *viewModel) endChange(done changeDone) {
	m.change.isDone, m.change.err = true, done.err
	if done.listErr != nil {
		m.change.printed += fmt.Sprintf("cannot tell what is installed now: %v\n", done.listErr)
		return
	}
	selected := m.selectedName()
	m.installed = done.installed
	m.selectPackage(selected)
	for name, c := range m.checked {
		// An Override can replace a version by the same one, so look again.
		if c.isOutdated() && (m.change.name == "" || m.change.name == name) {
			delete(m.checked, name)
			delete(m.checking, name)
		}
	}
	m.check()
	m.updateDetails()
}

// selectPackage selects the Package called name if the list has it.
func (m *viewModel) selectPackage(name string) {
	if i := slices.IndexFunc(m.rows(), func(row []string) bool { return row[0] == name }); i >= 0 {
		m.selected = i
	}
}

// indexOfInstalled returns the index of the installed Package called name, or -1.
func (m viewModel) indexOfInstalled(name string) int {
	return slices.IndexFunc(m.installed, func(p installedPackage) bool { return p.Name == name })
}

// selectedName is the name of the Package in the selected row, or "".
func (m viewModel) selectedName() string {
	switch {
	case m.selected >= m.rowCount():
		return ""
	case m.isSearching:
		return m.found[m.selected]
	}
	return m.installed[m.selected].Name
}

// These say which changes the user can now start.

func (m viewModel) canInstall() bool {
	return !m.isChanging() && m.isSearching && m.selectedName() != "" && !m.isSelectedInstalled()
}

// canChangeSelected reports whether the selected Package can be upgraded or removed.
func (m viewModel) canChangeSelected() bool { return !m.isChanging() && m.isSelectedInstalled() }

func (m viewModel) canRollBack() bool {
	return m.canChangeSelected() && m.installed[m.indexOfInstalled(m.selectedName())].previous != ""
}

func (m viewModel) canUpgradeAll() bool {
	return !m.isChanging() && !m.isSearching && len(m.installed) > 0
}

func (m viewModel) isSelectedInstalled() bool { return m.indexOfInstalled(m.selectedName()) >= 0 }

// pressChange handles a key that may start a change.
func (m *viewModel) pressChange(key tea.KeyPressMsg) {
	name := m.selectedName()
	switch key.String() {
	case "i":
		if m.canInstall() {
			m.startChange("installing "+name, name, func(ctx context.Context, a App) error { return a.install(ctx, name) })
		}
	case "u":
		if m.canChangeSelected() {
			m.startChange("upgrading "+name, name, func(ctx context.Context, a App) error { return a.upgrade(ctx, name) })
		}
	case "U":
		if m.canUpgradeAll() {
			m.startChange("upgrading all Packages", "", func(ctx context.Context, a App) error { return a.upgradeAll(ctx) })
		}
	case "x":
		if m.canChangeSelected() {
			text := fmt.Sprintf("Remove %s?", name)
			m.question = &question{
				text: text, shortText: text, confirms: "remove",
				doing: "removing " + name, name: name,
				command: func(_ context.Context, a App) error { return a.remove(name) },
			}
		}
	case "r":
		if m.canRollBack() {
			p := m.installed[m.indexOfInstalled(name)]
			m.question = &question{
				text:      fmt.Sprintf("Roll back %s from %s to %s?", name, p.Version, p.previous),
				shortText: fmt.Sprintf("Roll back %s?", name), confirms: "roll back",
				doing: "rolling back " + name, name: name,
				command: func(_ context.Context, a App) error { return a.rollback(name) },
			}
		}
	}
}

// question asks the user to confirm a change.
type question struct {
	text      string
	shortText string // for a screen with no room for text
	confirms  string // what "y" does
	// These are what startChange takes.
	doing, name string
	command     func(context.Context, App) error
}

// changeHints explains the keys that pressChange now handles, and the one for the
// report on the last change.
func (m viewModel) changeHints() []hint {
	var hints []hint
	if m.canInstall() {
		hints = append(hints, hint{"i", "install", 0})
	}
	if m.canChangeSelected() {
		hints = append(hints, hint{"u", "upgrade", 0})
	}
	if m.canUpgradeAll() {
		hints = append(hints, hint{"U", "upgrade all", 3})
	}
	if m.canRollBack() {
		hints = append(hints, hint{"r", "roll back", 2})
	}
	if m.canChangeSelected() {
		hints = append(hints, hint{"x", "remove", 0})
	}
	if m.change != nil {
		hints = append(hints, hint{"o", "output", 2})
	}
	return hints
}

// pressReading handles a key while the user reads a page, and reports whether it is
// one to quit with.
func (m *viewModel) pressReading(key tea.KeyPressMsg) (quits bool) {
	switch key.String() {
	case "q":
		return true
	case "esc":
		m.isReading, m.details = false, nil
	case "o":
		m.isReading = m.details != nil // it closes only the report, which it opened
	case "up", "k":
		m.readFrom--
	case "down", "j":
		m.readFrom++
	case "home":
		m.readFrom = 0
	case "end":
		m.readFrom = len(m.page())
	case "pgup":
		m.readFrom -= m.pageSize()
	case "pgdown":
		m.readFrom += m.pageSize()
	}
	return false
}

// reportLines has all there is to say about the last change: how far it is or why
// it failed, and then what the command has printed.
func (m viewModel) reportLines() []string {
	c := m.change
	var lines []string
	if !c.isDone {
		status := strings.ToUpper(c.doing[:1]) + c.doing[1:] + "…"
		status = underWay.Styled(status)
		if c.download.done > 0 {
			amount := "   " + c.download.String()
			room := m.width - ansi.StringWidth(status+amount) - 3
			status += c.download.bar(min(room, 24)) + amount
		}
		lines = append(lines, status)
	}
	if c.err != nil {
		lines = append(lines, styled(failed, m.wrapPrinted(c.err.Error()))...)
	}
	return append(lines, m.wrapPrinted(c.printed)...)
}

// changeNotes is as much of the report as fits in the given number of lines. It
// ends with the newest line while the change is under way.
func (m viewModel) changeNotes(room int) []string {
	if m.change == nil {
		return nil
	}
	lines := m.reportLines()
	switch {
	case len(lines) <= room:
		return lines
	case room < 2:
		return lines[:room]
	case m.isChanging():
		return append(lines[:1:1], lines[len(lines)-room+1:]...)
	}
	return append(lines[:room-1:room-1], weak.Styled(fmt.Sprintf("… %d more lines; press o to read all", len(lines)-room+1)))
}

func (p downloadProgress) String() string {
	const megabyte = 1e6
	if p.total <= 0 {
		return fmt.Sprintf("%.1f MB", float64(p.done)/megabyte)
	}
	return fmt.Sprintf("%.1f of %.1f MB (%d%%)", float64(p.done)/megabyte, float64(p.total)/megabyte, 100*p.done/p.total)
}

// bar draws how much has arrived, in the given number of columns. It is "" if that
// is too few or the total is unknown.
func (p downloadProgress) bar(columns int) string {
	if columns < 8 || p.total <= 0 {
		return ""
	}
	full := int(min(p.done, p.total) * int64(columns) / p.total)
	return "   " + underWay.Styled(strings.Repeat("━", full)) + weak.Styled(strings.Repeat("─", columns-full))
}

// wrapPrinted fits text that a command would print into the view's width, and
// keeps its lines and their indentation.
func (m viewModel) wrapPrinted(text string) []string {
	var lines []string
	for line := range strings.Lines(text) {
		line = ansi.Strip(strings.ReplaceAll(line, "\t", "    "))
		line = strings.TrimRight(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, line), " ")
		wrapped := strings.Split(ansi.Wrap(line, m.width, ""), "\n")
		switch {
		case strings.HasPrefix(line, "Downloading "): // what comes of it matters more
			styled(weak, wrapped)
		case strings.HasPrefix(line, "Warning: "):
			styled(noticed, wrapped)
		}
		lines = append(lines, wrapped...)
	}
	return lines
}
