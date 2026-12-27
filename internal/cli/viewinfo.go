package cli

import (
	"slices"
	"strings"
)

// This is the part of the full-screen view that shows the details of one Package.

// details is what the view shows of the Package called name. They are punch info's.
type details struct {
	name string
	info *packageInfo // nil until it is gathered
	err  error        // why it cannot be gathered
}

// openDetails shows the details of the selected Package. If its newest version could not
// be found before, the worker is to try again.
func (m *viewModel) openDetails() {
	if name := m.selectedName(); name != "" {
		m.isReading, m.readFrom = true, 0
		m.details = &details{name: name}
		if newest := m.newest[name]; newest != nil && newest.version == "" {
			delete(m.newest, name)
		}
		m.updateDetails()
	}
}

// updateDetails has the worker gather again what the open details show, if any are. The
// earlier ones stay until then.
func (m *viewModel) updateDetails() {
	if m.details != nil {
		m.infoRequests++
		m.worker.startInfo(m.catalogues, m.details.name, m.infoRequests)
	}
}

// endGathering shows what the worker has gathered, unless it is no longer asked for. It
// has the worker look for the newest version if that is still to be done, but not in
// Catalogues that newer ones are about to follow.
func (m *viewModel) endGathering(gathered infoGathered) {
	d := m.details
	if d == nil || gathered.request != m.infoRequests {
		return
	}
	d.info, d.err = nil, gathered.err
	if gathered.err != nil {
		return
	}
	d.info = &gathered.info
	m.noticeInstalled(gathered.info.installed)
	r := gathered.info.recipe
	if _, isSought := m.newest[d.name]; gathered.info.canAsk && !isSought && (r.isShared || !m.catalogues.isRefreshing) {
		m.newest[d.name] = nil
		m.worker.startFindNewest(m.catalogues, r)
	}
}

// noticeInstalled updates the list if another punch has changed p since. The end of a
// change that is under way does so itself.
func (m *viewModel) noticeInstalled(p installedPackage) {
	i := m.indexOfInstalled(p.Name)
	if m.isChanging() || i < 0 && !p.isInstalled() || i >= 0 && m.installed[i] == p {
		return
	}
	installed := slices.DeleteFunc(slices.Clone(m.installed), func(old installedPackage) bool { return old.Name == p.Name })
	if p.isInstalled() {
		installed = append(installed, p)
		slices.SortFunc(installed, func(a, b installedPackage) int { return strings.Compare(a.Name, b.Name) })
	}
	m.installed = installed
	m.selectPackage(p.Name)
	m.check()
}

// page has all lines of what the user reads in place of the list.
func (m viewModel) page() []string {
	if m.details == nil {
		return m.reportLines()
	}
	return m.detailLines()
}

func (m viewModel) detailLines() []string {
	d := m.details
	switch {
	case d.err != nil:
		return styled(failed, m.wrapPrinted(d.err.Error()))
	case d.info == nil:
		return []string{strong.Styled(d.name)}
	}
	var checked *packageChecked
	if c, ok := m.checked[d.name]; ok && c.installed == d.info.installed {
		checked = &c
	}
	facts, notes := d.info.report(m.newest[d.name], checked)
	lines := append([]string{strong.Styled(facts[0])}, m.wrapPrinted(strings.Join(facts[1:], "\n"))...)
	if m.catalogues != nil {
		for _, warning := range m.catalogues.warnings {
			notes = append(notes, "Warning: "+warning)
		}
	}
	if len(notes) > 0 {
		lines = append(lines, "")
	}
	for _, note := range notes {
		lines = append(lines, styled(noticed, m.wrap(note))...)
	}
	return lines
}
