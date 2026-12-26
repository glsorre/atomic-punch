package cli

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// viewModel is the state of the full-screen view. It does nothing that may take
// long.
type viewModel struct {
	width, height int
	installed     []installedPackage
	checked       map[string]packageChecked // by Package name
	catalogues    *cataloguesLoaded         // nil until they are loaded
	isTyping      bool                      // whether keys go to the search text
	searchText    string
	found         []string // names of the Packages that match searchText
	searchErr     error
	selected      int    // index of a row
	top           int    // index of the first row on the screen
	crash         string // why the view had to quit, or ""
}

func newViewModel(installed []installedPackage) viewModel {
	return viewModel{installed: installed, checked: map[string]packageChecked{}}
}

func (m viewModel) Init() tea.Cmd { return nil }

func (m viewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case cataloguesLoaded:
		m.catalogues = &msg
		m.search()
	case packageChecked:
		m.checked[msg.name] = msg
	case crashed:
		m.crash = string(msg)
		return m, tea.Quit
	case tea.PasteMsg:
		if m.isTyping {
			m.searchFor(m.searchText + strings.Join(strings.Fields(ansi.Strip(msg.Content)), " "))
		}
	case tea.KeyPressMsg:
		if m.press(msg) {
			return m, tea.Quit
		}
	}
	m.scroll()
	return m, nil
}

// press handles a key and reports whether it is one to quit with.
func (m *viewModel) press(key tea.KeyPressMsg) (quits bool) {
	switch key.String() {
	case "ctrl+c":
		return true
	case "up":
		m.selected--
		return false
	case "down":
		m.selected++
		return false
	case "pgup":
		m.selected -= m.pageSize()
		return false
	case "pgdown":
		m.selected += m.pageSize()
		return false
	case "esc":
		m.isTyping = false
		m.searchFor("")
		return false
	}
	if !m.isTyping {
		switch key.String() {
		case "q":
			return true
		case "/":
			m.isTyping = true
			m.searchFor(m.searchText)
		}
		return false
	}
	switch key.String() {
	case "enter":
		m.isTyping = false
	case "backspace":
		if runes := []rune(m.searchText); len(runes) > 0 {
			m.searchFor(string(runes[:len(runes)-1]))
		}
	default:
		if key.Text != "" {
			m.searchFor(m.searchText + key.Text)
		}
	}
	return false
}

// isSearching reports whether the list has what the search found, rather than
// what is installed.
func (m viewModel) isSearching() bool { return m.isTyping || m.searchText != "" }

func (m *viewModel) searchFor(text string) {
	m.searchText, m.selected = text, 0
	m.search()
}

// search finds the Packages that match the search text, once it can.
func (m *viewModel) search() {
	m.found, m.searchErr = nil, nil
	if !m.isSearching() || m.catalogues == nil {
		return
	}
	if m.catalogues.err != nil { // the footer has it
		return
	}
	m.found, m.searchErr = m.catalogues.available.search(m.searchText)
	if m.searchErr == nil && len(m.found) == 0 {
		m.searchErr = noMatch(m.searchText)
	}
}

// scroll keeps the selected row within the list and on the screen.
func (m *viewModel) scroll() {
	m.selected = max(0, min(m.selected, len(m.rows())-1))
	m.top = max(m.selected-m.pageSize()+1, min(m.top, m.selected))
}

var (
	strong  = ansi.Style{}.Bold()
	weak    = ansi.Style{}.Faint()
	noticed = ansi.Style{}.ForegroundColor(ansi.Yellow)
)

func (m viewModel) View() tea.View {
	const searchLabel = "Search: "
	lines := []string{strong.Styled(m.title()), ""}
	if status := m.networkStatus(); status != "" {
		lines[0] += "   " + noticed.Styled(status)
	}
	if m.isSearching() {
		lines[1] = searchLabel + m.searchText
	}
	rows := alignColumns(m.rows())
	for i := m.top; i < min(m.top+m.pageSize(), len(rows)); i++ {
		if i == m.selected {
			lines = append(lines, strong.Styled("> "+rows[i]))
		} else {
			lines = append(lines, "  "+rows[i])
		}
	}
	lines = append(lines, m.footer()...)
	lines = lines[:min(len(lines), m.height)]
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], m.width, "…")
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	if m.isTyping {
		v.Cursor = tea.NewCursor(min(ansi.StringWidth(searchLabel+m.searchText), m.width-1), 1)
	}
	return v
}

// pageSize is how many rows fit on the screen. It is at least 1.
func (m viewModel) pageSize() int {
	const header = 2
	return max(1, m.height-header-len(m.footer()))
}

// title sums up what is installed.
func (m viewModel) title() string {
	outdated, unknown := 0, 0
	for _, c := range m.checked {
		if c.isOutdated() {
			outdated++
		} else if c.err != nil {
			unknown++
		}
	}
	title := fmt.Sprintf("%d installed, ", len(m.installed))
	switch {
	case len(m.installed) == 0:
		return "Nothing is installed"
	case len(m.checked) < len(m.installed):
		return title + "checking for newer versions…"
	case outdated+unknown == 0:
		return title + "all up to date"
	}
	title += fmt.Sprintf("%d outdated", outdated)
	if unknown > 0 {
		title += fmt.Sprintf(", %d unknown", unknown)
	}
	return title
}

// networkStatus tells if what is shown may be out of date.
func (m viewModel) networkStatus() string {
	switch {
	case m.catalogues == nil || m.catalogues.isRefreshing:
		return "Refreshing the Catalogues…"
	case m.catalogues.available.isOffline:
		return "Offline"
	}
	for _, c := range m.checked {
		if c.isOffline() {
			return "Offline"
		}
	}
	return ""
}

// rows has the columns of each row of the list. The first is a Package's name.
func (m viewModel) rows() [][]string {
	var rows [][]string
	if m.isSearching() {
		for _, name := range m.found {
			row := []string{name, m.catalogues.available.describe(name), ""}
			if i := slices.IndexFunc(m.installed, func(p installedPackage) bool { return p.Name == name }); i >= 0 {
				row[2] = "installed " + m.installed[i].Version
			}
			rows = append(rows, row)
		}
		return rows
	}
	for _, p := range m.installed {
		row := []string{p.Name, p.Version, "", ""}
		if p.track != "" {
			row[2] = p.track.String()
		}
		if c, ok := m.checked[p.Name]; ok && c.err != nil {
			row[3] = noticed.Styled("cannot check")
		} else if ok && c.isOutdated() {
			row[3] = noticed.Styled(c.release.Version + " available")
		}
		rows = append(rows, row)
	}
	return rows
}

func alignColumns(rows [][]string) []string {
	var widths []int
	for _, row := range rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], ansi.StringWidth(cell))
		}
	}
	lines := make([]string, len(rows))
	for i, row := range rows {
		var line strings.Builder
		for j, cell := range row {
			line.WriteString(cell + strings.Repeat(" ", widths[j]-ansi.StringWidth(cell)+2))
		}
		lines[i] = strings.TrimRight(line.String(), " ")
	}
	return lines
}

// footer explains the selected row and the keys, and has any warnings.
func (m viewModel) footer() []string {
	var notes []string
	if m.catalogues != nil {
		for _, warning := range m.catalogues.warnings {
			notes = append(notes, m.wrap("Warning: "+warning)...)
		}
		if err := m.catalogues.err; err != nil {
			notes = append(notes, m.wrap(err.Error())...)
		}
	}
	if rows := m.rows(); m.selected < len(rows) {
		if c, ok := m.checked[rows[m.selected][0]]; ok && c.explanation() != "" && m.catalogues.err == nil {
			notes = append(notes, m.wrap(c.explanation())...)
		}
	}
	if m.searchErr != nil {
		notes = append(notes, m.wrap(m.searchErr.Error())...)
	}
	// The list must keep most of a small screen.
	notes = notes[:min(len(notes), m.height/3)]
	return append(append([]string{""}, notes...), weak.Styled(m.help()))
}

func (m viewModel) help() string {
	switch {
	case m.isTyping:
		return "type to search   ↑↓ move   enter done   esc installed Packages"
	case m.isSearching():
		return "/ search   ↑↓ move   esc installed Packages   q quit"
	}
	return "/ search   ↑↓ move   q quit"
}

// wrap breaks a message, which may be from another program, into lines.
func (m viewModel) wrap(message string) []string {
	message = strings.Join(strings.Fields(ansi.Strip(message)), " ")
	return strings.Split(ansi.Wrap(message, m.width, ""), "\n")
}
