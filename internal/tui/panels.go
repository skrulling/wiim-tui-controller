package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/skrulling/wiim-tui-controller/internal/wiim"
)

// Panels, lazygit-style: 1/2/3 or Tab move the focus, and the arrow keys and
// Enter act on the focused panel. Letter shortcuts work everywhere.
const (
	panelSpeakers = iota
	panelPlayer
	panelSettings
	panelCount
)

var panelNames = [panelCount]string{"Speakers", "Player", "Settings"}

type rect struct{ x, y, w, h int }

func (r rect) contains(x, y int) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

// panelKey handles the keys whose meaning depends on the focused panel:
// ↑↓ and Enter. (← → and h/l move between panels, as in lazygit.)
func (m *model) panelKey(s wiim.Speaker, key string) (tea.Cmd, bool) {
	switch m.focus {
	case panelSpeakers:
		switch key {
		case "up", "k":
			m.moveSelection(-1)
			return m.extrasForSelection(), true
		case "down", "j":
			m.moveSelection(1)
			return m.extrasForSelection(), true
		case "enter":
			m.openActions(s)
			return nil, true
		}

	case panelPlayer:
		switch key {
		case "up", "k":
			return m.changeVolume(s, volumeStep), true
		case "down", "j":
			return m.changeVolume(s, -volumeStep), true
		case "enter":
			return m.togglePlay(m.leaderOf(s)), true
		}

	case panelSettings:
		set := m.settings(s)
		m.settingCursor = max(0, min(m.settingCursor, len(set)-1))
		switch key {
		case "up", "k":
			m.settingCursor = (m.settingCursor - 1 + len(set)) % len(set)
			return nil, true
		case "down", "j":
			m.settingCursor = (m.settingCursor + 1) % len(set)
			return nil, true
		case "enter":
			return set[m.settingCursor].open(), true
		}
	}
	return nil, false
}

// focusPanel moves the focus by d panels (← → h l tab), wrapping around.
func (m *model) focusPanel(d int) {
	m.focus = (m.focus + d + panelCount) % panelCount
}

// ---- Settings panel -----------------------------------------------------------------

type setting struct {
	label string
	value string
	open  func() tea.Cmd // Enter
}

func (m *model) settings(s wiim.Speaker) []setting {
	st := m.state(s.Host)
	leader := m.leaderOf(s)
	follower := s.IsFollower() && leader.Host != s.Host
	var out []setting
	add := func(label, value string, open func() tea.Cmd) {
		out = append(out, setting{label: label, value: value, open: open})
	}

	if s.IsBasic() {
		explain := func() tea.Cmd {
			m.flash("This speaker only answers over UPnP, so only playback and volume work here", false)
			return nil
		}
		add("Name", s.Name, explain)
		add("Control", "basic: playback and volume", explain)
		return out
	}
	if s.Has(wiim.FeatureRename) {
		add("Name", s.Name, func() tea.Cmd { return m.openRename(s) })
	}
	if s.Has(wiim.FeatureGroup) {
		add("Group", m.roleText(s), func() tea.Cmd { return m.openGroupMenu(s) })
	}
	if !follower && s.Has(wiim.FeatureInput) {
		add("Input", wiim.SourceName(st.status.Mode), func() tea.Cmd { return m.openInputs(s) })
	}
	if !follower && s.Has(wiim.FeatureEQ) {
		add("EQ", "choose a preset", func() tea.Cmd { return m.openEQ(s) })
	}
	bal, sleep := "…", "…"
	if st.extrasLoaded {
		bal = balanceText(st.balance)
		sleep = "off"
		if st.sleep > 0 {
			sleep = shortDuration(st.sleep) + " left"
		}
	}
	if s.Has(wiim.FeatureBalance) {
		add("Balance", bal, func() tea.Cmd { return m.openBalance(s) })
	}
	if s.Has(wiim.FeatureSleep) {
		add("Sleep timer", sleep, func() tea.Cmd { return m.openSleep(s) })
	}
	if s.Has(wiim.FeatureLight) {
		add("Status light", "on or off", func() tea.Cmd { return m.openLight(s) })
	}
	if s.Has(wiim.FeatureReboot) {
		add("Restart", "", func() tea.Cmd { return m.confirmReboot(s) })
	}
	return out
}

// openGroupMenu shows the group actions that apply to the speaker.
func (m *model) openGroupMenu(s wiim.Speaker) tea.Cmd {
	mn := &menu{title: "Group · " + s.Name, note: m.roleText(s)}
	for _, a := range m.actions(s) {
		if a.section == "Group" {
			hint := ""
			if len(a.keys) > 0 {
				hint = a.keys[0]
			}
			mn.items = append(mn.items, menuItem{label: a.label, hint: hint, run: a.run})
		}
	}
	if len(mn.items) == 0 {
		m.flash("No other speakers to group with", true)
		return nil
	}
	m.menu = mn
	return nil
}

func (m *model) roleText(s wiim.Speaker) string {
	leader := m.leaderOf(s)
	switch {
	case s.IsFollower() && leader.Host != s.Host:
		if leader.Group.IsStereoPair() {
			return "Stereo pair with " + leader.Name
		}
		return "Follows " + leader.Name
	case s.Group.IsStereoPair():
		return "Stereo pair main speaker"
	case len(s.Followers) > 0:
		return fmt.Sprintf("Leads a group of %d", len(s.Followers)+1)
	}
	return "Plays on its own"
}

func (m *model) settingsBody(s wiim.Speaker, w int) string {
	set := m.settings(s)
	m.settingCursor = max(0, min(m.settingCursor, len(set)-1))
	focused := m.focus == panelSettings

	leftW := w
	info := []string{
		subtleSt.Render("Model     ") + s.Model(),
		subtleSt.Render("Address   ") + s.Host,
		subtleSt.Render("Wi-Fi     ") + wifiText(s.Info.RSSI),
		subtleSt.Render("Firmware  ") + firmwareText(s.Info.Firmware),
	}
	if s.IsBasic() {
		info = []string{
			subtleSt.Render("Model     ") + s.Model(),
			subtleSt.Render("Address   ") + s.Host,
			subtleSt.Render("Control   ") + "UPnP",
		}
	}
	showInfo := w >= 76
	if showInfo {
		leftW = w - 36
	}

	var left []string
	for i, st := range set {
		label := pad(st.label, 14)
		hint := ""
		if focused && i == m.settingCursor {
			hint = subtleSt.Render("  enter")
		}
		val := truncate(st.value, leftW-16-lipgloss.Width(hint))
		line := "  " + subtleSt.Render(label) + val + hint
		if i == m.settingCursor {
			if focused {
				line = keySt.Render("▸ ") + selSt.Render(label) + selSt.Render(val) + hint
			} else {
				line = "  " + label + val
			}
		}
		left = append(left, line)
	}

	if !showInfo {
		return strings.Join(left, "\n") + "\n\n" + strings.Join(info, "\n")
	}
	var lines []string
	for i := 0; i < max(len(left), len(info)); i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(info) {
			r = info[i]
		}
		lines = append(lines, pad(l, leftW+2)+r)
	}
	return strings.Join(lines, "\n")
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// openKeysMenu is lazygit's "?" menu: every key for the focused panel and the
// selected speaker, and Enter runs the highlighted one.
func (m *model) openKeysMenu() {
	mn := &menu{title: "Keys · " + panelNames[m.focus]}
	item := func(label, hint string, run func() tea.Cmd) {
		mn.items = append(mn.items, menuItem{label: label, hint: hint, run: run})
	}
	header := func(t string) { mn.items = append(mn.items, menuItem{label: t, header: true}) }

	s := m.selectedSpeaker()
	header(fmt.Sprintf("%d %s", m.focus+1, panelNames[m.focus]))
	switch m.focus {
	case panelSpeakers:
		item("Choose speaker", "↑↓", nil)
		if s != nil {
			sp := *s
			item("All actions for "+sp.Name, "enter", func() tea.Cmd { m.openActions(sp); return nil })
		}
	case panelPlayer:
		if s != nil {
			sp := *s
			item("Play / pause", "enter", func() tea.Cmd { return m.togglePlay(m.leaderOf(sp)) })
			item("Volume up", "↑", func() tea.Cmd { return m.changeVolume(sp, volumeStep) })
			item("Volume down", "↓", func() tea.Cmd { return m.changeVolume(sp, -volumeStep) })
		}
	case panelSettings:
		item("Choose setting", "↑↓", nil)
		if s != nil {
			set := m.settings(*s)
			if m.settingCursor < len(set) {
				st := set[m.settingCursor]
				label := "Change " + strings.ToLower(st.label)
				if s.IsBasic() {
					label = "What works on this speaker"
				}
				item(label, "enter", st.open)
			}
		}
	}

	if s != nil {
		sp := *s
		header("Volume")
		item("Louder", "+", func() tea.Cmd { return m.changeVolume(sp, volumeStep) })
		item("Quieter", "-", func() tea.Cmd { return m.changeVolume(sp, -volumeStep) })
		item("Much louder", "]", func() tea.Cmd { return m.changeVolume(sp, bigStep) })
		item("Much quieter", "[", func() tea.Cmd { return m.changeVolume(sp, -bigStep) })
		section := ""
		for _, a := range m.actions(sp) {
			if a.section != section {
				section = a.section
				header(section)
			}
			hint := ""
			if len(a.keys) > 0 {
				hint = a.keys[0]
			}
			item(a.label, hint, a.run)
		}
	}

	header("Panels")
	for p := 0; p < panelCount; p++ {
		p := p
		item("Go to "+panelNames[p], fmt.Sprint(p+1), func() tea.Cmd { m.focus = p; return nil })
	}
	item("Next / previous panel", "←→ tab", nil)
	item("Back to Speakers", "esc", func() tea.Cmd { m.focus = panelSpeakers; return nil })
	item("Scan for speakers again", "r", func() tea.Cmd {
		m.scanning = true
		return m.rediscover()
	})
	item("Quit", "q", func() tea.Cmd { return tea.Quit })
	mn.first()
	m.menu = mn
}

// firmwareText is the version number from either firmware format:
// "Linkplay.5.2.829446" or "audiopro_c20-user 1.56 1.56 1.56.634269 test-keys".
func firmwareText(fw string) string {
	best := strings.TrimPrefix(fw, "Linkplay.")
	if f := strings.Fields(fw); len(f) > 1 {
		best = ""
		for _, p := range f {
			if strings.Count(p, ".") > strings.Count(best, ".") && strings.Trim(p, "0123456789.") == "" {
				best = p
			}
		}
	}
	return best
}
