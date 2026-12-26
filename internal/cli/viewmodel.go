package cli

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// viewModel is the state of the full-screen view. It does nothing that may take
// long, but leaves that to its worker.
type viewModel struct {
	worker        *viewWorker
	width, height int
	installed     []installedPackage
	checked       map[string]packageChecked   // by Package name
	checking      map[string]installedPackage // those being checked, by name
	catalogues    *cataloguesLoaded           // nil until they are loaded
	isSearching   bool                        // whether the list has what the search found, rather than what is installed
	isTyping      bool                        // whether keys go to the search text
	searchText    string
	found         []string // names of the Packages that match searchText
	searchErr     error
	selected      int     // index of a row
	top           int     // index of the first row on the screen
	change        *change // the current or last one; nil if none, or dismissed
	isReading     bool    // whether the change's report takes the place of the list
	readFrom      int     // index of the first line of the report on the screen
	toRemove      string  // name of the Package that the user is to confirm to remove, or ""
	crash         string  // why the view had to quit, or ""
}

func newViewModel(installed []installedPackage, worker *viewWorker) viewModel {
	return viewModel{
		worker:    worker,
		installed: installed,
		checked:   map[string]packageChecked{},
		checking:  map[string]installedPackage{},
	}
}

func (m viewModel) Init() tea.Cmd { return nil }

func (m viewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case cataloguesLoaded:
		selected := m.selectedName()
		m.catalogues = &msg
		m.search()
		m.selectPackage(selected)
		m.check()
	case packageChecked:
		if m.checking[msg.installed.Name] == msg.installed {
			delete(m.checking, msg.installed.Name)
		}
		if slices.Contains(m.installed, msg.installed) { // else it has changed since
			m.checked[msg.installed.Name] = msg
		}
	case changePrinted:
		m.change.printed += string(msg)
		m.change.download = downloadProgress{} // it is over, or has failed
	case downloadProgress:
		m.change.download = msg
	case changeDone:
		m.endChange(msg)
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
	if key.String() == "ctrl+c" {
		return true
	}
	if m.toRemove != "" {
		if key.String() == "y" {
			m.remove(m.toRemove)
		}
		m.toRemove = ""
		return false
	}
	if m.isReading {
		return m.pressReading(key)
	}
	switch key.String() {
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
		if !m.isChanging() {
			m.change = nil
		}
		m.isSearching, m.isTyping = false, false
		m.searchFor("")
		return false
	}
	if !m.isTyping {
		switch key.String() {
		case "q":
			return true
		case "/":
			m.isSearching, m.isTyping = true, true
			m.searchFor(m.searchText)
		case "o":
			m.isReading, m.readFrom = m.change != nil, 0
		default:
			m.pressChange(key)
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

func (m *viewModel) searchFor(text string) {
	m.searchText, m.selected = text, 0
	m.search()
}

// search finds the Packages that match the search text, once it can.
func (m *viewModel) search() {
	m.found, m.searchErr = nil, nil
	if !m.isSearching || m.catalogues == nil {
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

// check has the worker check the installed Packages whose state is unknown, or may
// be another with the Catalogues that are now loaded. It does not ask an Upstream
// again about those from elsewhere than the Shared Catalogue.
func (m *viewModel) check() {
	checked := map[string]packageChecked{}
	for _, p := range m.installed {
		c, ok := m.checked[p.Name]
		if ok = ok && c.installed == p; ok {
			checked[p.Name] = c
		}
		if m.catalogues == nil || m.catalogues.isRefreshing {
			continue
		}
		if err := m.catalogues.err; err != nil {
			checked[p.Name] = packageChecked{installed: p, err: err}
			continue
		}
		isKnown := ok && c.err == nil && !c.recipe.isShared
		if !isKnown && m.checking[p.Name] != p {
			m.checking[p.Name] = p
			m.worker.startCheck(m.catalogues.available, p)
		}
	}
	m.checked = checked
}

// scroll keeps the selected row within the list and on the screen, and the report
// on the last change on the screen.
func (m *viewModel) scroll() {
	if m.isReading {
		m.readFrom = max(0, min(m.readFrom, len(m.reportLines())-m.pageSize()))
	}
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
	if m.isSearching {
		lines[1] = searchLabel + m.searchText
	}
	if m.isReading {
		report := m.reportLines()
		lines[1] = ""
		lines = append(lines, report[m.readFrom:min(m.readFrom+m.pageSize(), len(report))]...)
	} else {
		rows := alignColumns(m.rows())
		for i := m.top; i < min(m.top+m.pageSize(), len(rows)); i++ {
			if i == m.selected {
				lines = append(lines, strong.Styled("> "+rows[i]))
			} else {
				lines = append(lines, "  "+rows[i])
			}
		}
	}
	lines = append(lines, m.footer()...)
	if last := len(lines) - 1; m.height > 0 && last >= m.height {
		lines = append(lines[:m.height-1], lines[last]) // it may be a question
	}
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
	if m.isSearching {
		for _, name := range m.found {
			row := []string{name, m.catalogues.available.describe(name), ""}
			if i := m.indexOfInstalled(name); i >= 0 {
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

// footer tells of the last change, explains the selected row and the keys, and
// has any warnings.
func (m viewModel) footer() []string {
	if m.isReading {
		return []string{"", weak.Styled(m.help())}
	}
	// The list must keep most of a small screen.
	room := m.height / 3
	notes := m.changeNotes(room)
	if m.catalogues != nil {
		for _, warning := range m.catalogues.warnings {
			if m.change == nil || !strings.Contains(m.change.printed, warning) {
				notes = append(notes, m.wrap("Warning: "+warning)...)
			}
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
	notes = notes[:min(len(notes), room)]
	help := weak.Styled(m.help())
	if m.toRemove != "" {
		help = noticed.Styled(fmt.Sprintf("Remove %s?   y remove   any other key keep", m.toRemove))
	}
	return append(append([]string{""}, notes...), help)
}

func (m viewModel) help() string {
	switch {
	case m.isReading:
		return "↑↓ scroll   esc close   q quit"
	case m.isTyping:
		return "type to search   ↑↓ move   enter done   esc installed Packages"
	case m.isSearching:
		return "/ search   ↑↓ move" + m.changeHelp() + "   esc back   q quit"
	}
	return "/ search   ↑↓ move" + m.changeHelp() + "   q quit"
}

// wrap breaks a message, which may be from another program, into lines.
func (m viewModel) wrap(message string) []string {
	message = strings.Join(strings.Fields(ansi.Strip(message)), " ")
	return strings.Split(ansi.Wrap(message, m.width, ""), "\n")
}
