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
	selected      int                     // index of a row
	top           int                     // index of the first row on the screen
	change        *change                 // the current or last one; nil if none, or dismissed
	isReading     bool                    // whether a page takes the place of the list: details, or else the change's report
	readFrom      int                     // index of the first line of the page on the screen
	details       *details                // of the Package that the user reads about, or nil
	infoRequests  int                     // how many times info was asked for; only the last answer counts
	newest        map[string]*newestFound // by Package name; nil for those being looked for
	question      *question               // what the user is to confirm, or nil
	crash         string                  // why the view had to quit, or ""
}

func newViewModel(installed []installedPackage, worker *viewWorker) viewModel {
	return viewModel{
		worker:    worker,
		installed: installed,
		checked:   map[string]packageChecked{},
		checking:  map[string]installedPackage{},
		newest:    map[string]*newestFound{},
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
		m.newest = map[string]*newestFound{}
		m.search()
		m.selectPackage(selected)
		m.check()
		m.updateDetails()
	case infoGathered:
		m.endGathering(msg)
	case newestAnswered:
		if msg.catalogues == m.catalogues {
			m.newest[msg.name] = &msg.newest
		}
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
	if q := m.question; q != nil {
		m.question = nil
		if key.String() == "y" {
			m.startChange(q.doing, q.name, q.command)
		}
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
	case "home":
		m.selected = 0
		return false
	case "end":
		m.selected = m.rowCount() - 1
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
		case "k":
			m.selected--
		case "j":
			m.selected++
		case "/":
			m.isSearching, m.isTyping = true, true
			m.searchFor(m.searchText)
		case "o":
			m.isReading, m.readFrom = m.change != nil, 0
		case "enter":
			m.openDetails()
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

// scroll keeps the selected row within the list and on the screen, and the page that
// the user reads on the screen.
func (m *viewModel) scroll() {
	if m.isReading {
		m.readFrom = max(0, min(m.readFrom, len(m.page())-m.pageSize()))
	}
	m.selected = max(0, min(m.selected, m.rowCount()-1))
	m.top = max(m.selected-m.pageSize()+1, min(m.top, m.selected))
}

// The styles use the terminal's own colors, so that they suit its theme. Color only
// repeats what the text says.
var (
	strong   = ansi.Style{}.Bold()
	weak     = ansi.Style{}.Faint()
	noticed  = ansi.Style{}.ForegroundColor(ansi.Yellow) // what the user may want to act on
	failed   = ansi.Style{}.ForegroundColor(ansi.Red)
	underWay = ansi.Style{}.ForegroundColor(ansi.Cyan)
	chosen   = ansi.Style{}.Bold().Reverse(true)
)

func (m viewModel) View() tea.View {
	lines := append([]string{m.titleLine()}, m.header()...)
	if m.isReading {
		page := m.page()
		lines = append(lines, page[m.readFrom:min(m.readFrom+m.pageSize(), len(page))]...)
	} else {
		lines = append(lines, m.list()...)
	}
	footer := m.footer()
	for len(lines)+len(footer) < m.height { // the footer stays at the bottom
		lines = append(lines, "")
	}
	lines = append(lines, footer...)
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

const searchLabel = "Search: "

// titleLine has the title, and on its right where in a long list the user is.
func (m viewModel) titleLine() string {
	line := m.title()
	if status := m.networkStatus(); status != "" {
		line += "   " + status
	}
	if count := m.rowCount(); !m.isReading && count > m.pageSize() {
		position := fmt.Sprintf("%d of %d", m.selected+1, count)
		if gap := m.width - ansi.StringWidth(line) - len(position); gap >= 3 {
			line += strings.Repeat(" ", gap) + weak.Styled(position)
		}
	}
	return line
}

// header has the lines between the title and the list. A small screen has fewer.
func (m viewModel) header() []string {
	var lines []string
	switch {
	case m.isReading:
		return []string{""}
	case m.isSearching:
		lines = append(lines, weak.Styled(searchLabel)+m.searchText)
	case m.height >= 10:
		lines = append(lines, "")
	}
	if headings, rows := m.table(); len(rows) > 0 && (m.height >= 10 || m.height >= 6 && !m.isSearching) {
		lines = append(lines, weak.Styled("  "+headings))
	}
	return lines
}

// list has the rows that are on the screen, or says what to do if nothing is
// installed.
func (m viewModel) list() []string {
	_, rows := m.table()
	if len(rows) == 0 && !m.isSearching {
		return []string{"Press / to search the Catalogues for a Package to install."}
	}
	var lines []string
	end := min(m.top+m.pageSize(), len(rows))
	for i := m.top; i < end; i++ {
		if i == m.selected {
			row := "> " + ansi.Strip(rows[i])
			row += strings.Repeat(" ", max(0, m.width-ansi.StringWidth(row)))
			lines = append(lines, chosen.Styled(row))
		} else {
			lines = append(lines, "  "+rows[i])
		}
	}
	return lines
}

// table has the headings and the rows of the list, in aligned columns. It leaves
// out the Tracks if there is no room for them.
func (m viewModel) table() (headings string, rows []string) {
	cells := [][]string{{"Package", "Version", "Track", ""}}
	if m.isSearching {
		cells[0] = []string{"Package", "Version", "", "Description"}
	}
	cells = append(cells, m.rows()...)
	lines := alignColumns(cells)
	if !m.isSearching && slices.ContainsFunc(lines, m.isTooWide) {
		for i, row := range cells {
			cells[i] = slices.Delete(row, 2, 3)
		}
		lines = alignColumns(cells)
	}
	return lines[0], lines[1:]
}

// isTooWide reports whether a line of the table does not fit on the screen.
func (m viewModel) isTooWide(line string) bool { return ansi.StringWidth(line)+2 > m.width }

// hiddenDescription is what the selected Package is, or "" if its row says so in full
// or it is unknown.
func (m viewModel) hiddenDescription() string {
	_, rows := m.table()
	if m.catalogues == nil || m.selected >= len(rows) || m.isSearching && !m.isTooWide(rows[m.selected]) {
		return ""
	}
	return m.catalogues.available.description(m.selectedName())
}

// pageSize is how many rows fit on the screen. It is at least 1.
func (m viewModel) pageSize() int {
	return max(1, m.height-1-len(m.header())-len(m.footer()))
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
		return strong.Styled("Nothing is installed")
	case len(m.checked) < len(m.installed):
		return strong.Styled(title) + underWay.Styled("checking for newer versions…")
	case outdated+unknown == 0:
		return strong.Styled(title + "all up to date")
	}
	count := fmt.Sprintf("%d outdated", outdated)
	if outdated > 0 {
		count = noticed.Bold().Styled(count)
	} else {
		count = strong.Styled(count)
	}
	title = strong.Styled(title) + count
	if unknown > 0 {
		title += strong.Styled(", ") + noticed.Bold().Styled(fmt.Sprintf("%d unknown", unknown))
	}
	return title
}

// networkStatus tells if what is shown may be out of date.
func (m viewModel) networkStatus() string {
	switch {
	case m.catalogues == nil || m.catalogues.isRefreshing:
		return underWay.Styled("Refreshing the Catalogues…")
	case m.catalogues.available.isOffline:
		return noticed.Styled("Offline")
	}
	for _, c := range m.checked {
		if c.isOffline() {
			return noticed.Styled("Offline")
		}
	}
	return ""
}

// rowCount is how many rows the list has.
func (m viewModel) rowCount() int {
	if m.isSearching {
		return len(m.found)
	}
	return len(m.installed)
}

// rows has the columns of each row of the list. The first is a Package's name.
func (m viewModel) rows() [][]string {
	var rows [][]string
	if m.isSearching {
		for _, name := range m.found {
			row := []string{name, m.catalogues.statuses[name], "", m.catalogues.available.description(name)}
			if i := m.indexOfInstalled(name); i >= 0 {
				row[2] = "installed " + m.installed[i].Version
				if m.checked[name].installed == m.installed[i] && m.checked[name].isOutdated() {
					row[2] = noticed.Styled(row[2])
				}
			}
			rows = append(rows, row)
		}
		return rows
	}
	for _, p := range m.installed {
		row := []string{p.Name, p.Version, "", ""}
		if p.track != "" {
			row[2] = weak.Styled(p.track.String())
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
// has any warnings. The description goes last, since the rest matters more if there
// is little room.
func (m viewModel) footer() []string {
	if m.isReading {
		return []string{"", m.help()}
	}
	// The list must keep most of a small screen.
	room := m.height / 3
	notes := m.changeNotes(room)
	if m.catalogues != nil {
		for _, warning := range m.catalogues.warnings {
			if m.change == nil || !strings.Contains(m.change.printed, warning) {
				notes = append(notes, styled(noticed, m.wrap("Warning: "+warning))...)
			}
		}
		if err := m.catalogues.err; err != nil {
			notes = append(notes, styled(failed, m.wrap(err.Error()))...)
		}
	}
	if name := m.selectedName(); name != "" {
		if c, ok := m.checked[name]; ok && c.explanation() != "" && m.catalogues.err == nil {
			style := weak
			if c.err != nil {
				style = noticed // as its row is
			}
			notes = append(notes, styled(style, m.wrap(c.explanation()))...)
		}
	}
	if m.searchErr != nil {
		notes = append(notes, m.wrap(m.searchErr.Error())...)
	}
	if description := m.hiddenDescription(); description != "" {
		notes = append(notes, m.wrap(description)...)
	}
	notes = notes[:min(len(notes), room)]
	help := m.help()
	if q := m.question; q != nil {
		hints := "   " + m.fit([]hint{{"y", q.confirms, 0}, {"any other key", "keep", 0}})
		text := q.text
		if ansi.StringWidth(text+hints) > m.width {
			text = q.shortText
		}
		help = noticed.Bold().Styled(text) + hints
	}
	return append(append([]string{""}, notes...), help)
}

// hint explains a key.
type hint struct {
	key, does string
	// spare orders the hints that a narrow screen can do without: the highest
	// goes first, and those with 0 stay.
	spare int
}

func (m viewModel) help() string {
	search, move, quit := hint{"/", "search", 1}, hint{"↑↓", "move", 5}, hint{"q", "quit", 0}
	hints := []hint{search, move}
	if m.selectedName() != "" {
		hints = append(hints, hint{"enter", "details", 4})
	}
	hints = append(hints, m.changeHints()...)
	switch {
	case m.isReading:
		return m.fit([]hint{{"↑↓", "scroll", 1}, {"esc", "close", 0}, quit})
	case m.isTyping:
		return m.fit([]hint{{"type", "to search", 2}, {"↑↓", "move", 1}, {"enter", "done", 0}, {"esc", "installed Packages", 0}})
	case m.isSearching:
		return m.fit(append(hints, hint{"esc", "back", 0}, quit))
	}
	return m.fit(append(hints, quit))
}

// fit puts the hints on one line, without those that there is no room for.
func (m viewModel) fit(hints []hint) string {
	for {
		var parts []string
		for _, h := range hints {
			parts = append(parts, h.key+" "+weak.Styled(h.does))
		}
		line := strings.Join(parts, "   ")
		if ansi.StringWidth(line) <= m.width || len(hints) == 0 {
			return line
		}
		most := slices.MaxFunc(hints, func(a, b hint) int { return a.spare - b.spare })
		if most.spare == 0 {
			return line
		}
		hints = slices.DeleteFunc(hints, func(h hint) bool { return h == most })
	}
}

func styled(style ansi.Style, lines []string) []string {
	for i := range lines {
		lines[i] = style.Styled(lines[i])
	}
	return lines
}

// wrap breaks a message, which may be from another program, into lines.
func (m viewModel) wrap(message string) []string {
	message = strings.Join(strings.Fields(ansi.Strip(message)), " ")
	return strings.Split(ansi.Wrap(message, m.width, ""), "\n")
}
