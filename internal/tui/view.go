package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/skrulling/wiim-tui-controller/internal/wiim"
)

var (
	accent    = lipgloss.AdaptiveColor{Light: "#7C3AED", Dark: "#A78BFA"}
	subtle    = lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#9CA3AF"}
	faint     = lipgloss.AdaptiveColor{Light: "#D1D5DB", Dark: "#3F3F46"}
	good      = lipgloss.AdaptiveColor{Light: "#059669", Dark: "#34D399"}
	bad       = lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"}
	warn      = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FBBF24"}
	titleSt   = lipgloss.NewStyle().Bold(true).Foreground(accent)
	subtleSt  = lipgloss.NewStyle().Foreground(subtle)
	selSt     = lipgloss.NewStyle().Bold(true)
	selRowSt  = lipgloss.NewStyle().Bold(true).Foreground(accent)
	keySt     = lipgloss.NewStyle().Foreground(accent).Bold(true)
	errSt     = lipgloss.NewStyle().Foreground(bad)
	okSt      = lipgloss.NewStyle().Foreground(good)
	warnSt    = lipgloss.NewStyle().Foreground(warn)
	barFillSt = lipgloss.NewStyle().Foreground(accent)
	barBackSt = lipgloss.NewStyle().Foreground(faint)
	borderSt  = lipgloss.NewStyle().Foreground(faint)
	activeSt  = lipgloss.NewStyle().Foreground(accent)
)

func (m *model) View() string {
	w := m.width
	if w == 0 {
		w = 80
	}
	w = min(w, 130)

	var b strings.Builder
	right := fmt.Sprintf("%d speaker%s", len(m.speakers), plural(len(m.speakers)))
	if m.scanning {
		right = "scanning…"
	}
	header := titleSt.Render("◉ WiiM") + strings.Repeat(" ", max(1, w-lipgloss.Width(right)-8)) + subtleSt.Render(right)
	b.WriteString(" " + header + "\n")

	if len(m.speakers) == 0 {
		var body string
		if m.scanning {
			body = subtleSt.Render("Looking for WiiM speakers on your network…")
		} else {
			body = "No WiiM speakers found.\n\n" + subtleSt.Render(
				"Make sure this computer is on the same network, then press r to scan\nagain, or start with --host <speaker IP>.")
		}
		b.WriteString(box("Speakers", body, w, true) + "\n")
		b.WriteString(m.footer(w))
		return b.String()
	}

	// Top: speakers and now playing, side by side when there's room.
	m.listTop = 2
	sel := m.selectedSpeaker()
	var top string
	if w >= 90 {
		lw := max(34, w*2/5)
		m.listWidth = lw
		list := m.listBody(lw - 4)
		np := m.nowPlayingBody(sel, w-lw-4)
		h := max(lipgloss.Height(list), lipgloss.Height(np))
		top = lipgloss.JoinHorizontal(lipgloss.Top,
			box("1 Speakers", padHeight(list, h), lw, true),
			box("2 Now playing", padHeight(np, h), w-lw, false))
	} else {
		m.listWidth = w
		top = box("1 Speakers", m.listBody(w-4), w, true) + "\n" +
			box("2 Now playing", m.nowPlayingBody(sel, w-4), w, false)
	}

	// A long menu gets the whole screen rather than scrolling in a sliver.
	if m.menu != nil {
		screenH := m.height
		if screenH == 0 {
			screenH = 40
		}
		avail := screenH - 1 - lipgloss.Height(top) - 1
		if need := m.menu.height(); need > avail && need > 12 {
			b.WriteString(m.menuView(w, screenH-2) + "\n")
			b.WriteString(m.footer(w))
			return b.String()
		}
		b.WriteString(top + "\n")
		b.WriteString(m.menuView(w, avail) + "\n")
		b.WriteString(m.footer(w))
		return b.String()
	}
	b.WriteString(top + "\n")

	// Bottom: a pop-up if one is open, otherwise the speaker's details.
	switch {
	case m.input != nil:
		b.WriteString(box(m.input.title, m.input.field.View()+"\n\n"+subtleSt.Render("enter save · esc cancel"), w, true) + "\n")
	case m.showHelp:
		b.WriteString(m.helpView(w) + "\n")
	case sel != nil:
		b.WriteString(box("3 Speaker", m.deviceBody(*sel, w-4), w, false) + "\n")
	}

	b.WriteString(m.footer(w))
	return b.String()
}

// ---- panels -----------------------------------------------------------------------

func (m *model) listBody(w int) string {
	var lines []string
	for _, s := range m.rows() {
		st := m.state(s.Host)
		selected := s.Host == m.selected
		var name string
		if s.IsFollower() {
			name = "  └ " + s.Name
			if ch := channelName(st.status.Channel); ch != "" && st.loaded {
				name += " (" + ch + ")"
			}
		} else {
			name = s.Name
		}
		info := ""
		switch {
		case st.err != nil:
			info = errSt.Render("offline")
		case !st.loaded:
			info = subtleSt.Render("…")
		case s.IsFollower():
			info = volText(st.status)
		default:
			info = stateIcon(st.status) + " " + volText(st.status)
		}
		marker := "  "
		name = truncate(name, w-lipgloss.Width(info)-3)
		if selected {
			marker = keySt.Render("▸ ")
			name = selRowSt.Render(name)
		} else if s.IsFollower() {
			name = subtleSt.Render(name)
		}
		lines = append(lines, marker+pad(name, w-lipgloss.Width(info)-2)+info)
	}
	return strings.Join(lines, "\n")
}

func (m *model) nowPlayingBody(sel *wiim.Speaker, w int) string {
	if sel == nil {
		return ""
	}
	leader := m.leaderOf(*sel)
	lst := m.state(leader.Host)
	st := m.state(sel.Host)
	if !lst.loaded {
		return subtleSt.Render("Connecting…")
	}
	var lines []string

	title, artist := lst.meta.Title, lst.meta.Artist
	if album := lst.meta.Album; album != "" && artist != "" {
		artist += " · " + album
	}
	if title == "" {
		if lst.status.State == "stop" || lst.status.Mode == 0 {
			title = subtleSt.Render("Nothing playing")
		} else {
			title = wiim.SourceName(lst.status.Mode)
		}
	}
	lines = append(lines, selSt.Render(truncate(title, w)))
	lines = append(lines, subtleSt.Render(truncate(artist, w)))
	lines = append(lines, "")

	// State, source and play mode
	parts := []string{stateIcon(lst.status) + " " + stateLabel(lst.status.State), wiim.SourceName(lst.status.Mode)}
	shuffle, repeat := wiim.PlayMode(lst.status.Loop)
	if shuffle {
		parts = append(parts, "⤮ shuffle")
	}
	if repeat == wiim.RepeatAll {
		parts = append(parts, "↻ repeat")
	} else if repeat == wiim.RepeatOne {
		parts = append(parts, "↻ repeat one")
	}
	line := strings.Join(parts, subtleSt.Render(" · "))
	if lst.status.Duration > 0 {
		pos := fmt.Sprintf("%s / %s", clock(lst.status.Position), clock(lst.status.Duration))
		lines = append(lines, pad(line, w-lipgloss.Width(pos))+subtleSt.Render(pos))
		lines = append(lines, bar(float64(lst.status.Position)/float64(lst.status.Duration), w, "━", "─"))
	} else {
		lines = append(lines, line, "")
	}
	lines = append(lines, "")

	// Volume of the selected speaker
	label := "Volume "
	if sel.IsFollower() {
		label = truncate(sel.Name, 14) + " "
	}
	val := fmt.Sprintf(" %3d", st.status.Volume)
	if st.status.Muted {
		val = errSt.Render(" muted")
	}
	bw := w - lipgloss.Width(label) - lipgloss.Width(val)
	vbar := bar(float64(st.status.Volume)/100, bw, "█", "░")
	if st.status.Muted {
		vbar = barBackSt.Render(strings.Repeat("░", max(0, bw)))
	}
	lines = append(lines, label+vbar+val)
	return strings.Join(lines, "\n")
}

func (m *model) deviceBody(s wiim.Speaker, w int) string {
	st := m.state(s.Host)
	leader := m.leaderOf(s)

	role := "Plays on its own"
	switch {
	case s.IsFollower() && leader.Host != s.Host:
		role = "Follows " + leader.Name
		if leader.Group.IsStereoPair() {
			role = "Stereo pair with " + leader.Name
		}
	case s.Group.IsStereoPair():
		role = "Stereo pair main speaker"
	case len(s.Followers) > 0:
		role = fmt.Sprintf("Leads a group of %d", len(s.Followers)+1)
	}

	field := func(k, v string) string { return subtleSt.Render(k+" ") + v }
	items := []string{
		field("Model", s.Model()),
		field("Address", s.Host),
		field("Group", role),
		field("Wi-Fi", wifiText(s.Info.RSSI)),
		field("Firmware", strings.TrimPrefix(s.Info.Firmware, "Linkplay.")),
	}
	if st.extrasLoaded {
		sleep := "off"
		if st.sleep > 0 {
			sleep = warnSt.Render(shortDuration(st.sleep) + " left")
		}
		items = append(items, field("Sleep timer", sleep), field("Balance", balanceText(st.balance)))
	}

	// Lay the fields out in as many columns as fit.
	colW := 0
	for _, it := range items {
		colW = max(colW, lipgloss.Width(it))
	}
	colW += 3
	cols := max(1, w/colW)
	var lines []string
	for i := 0; i < len(items); i += cols {
		var row []string
		for j := i; j < i+cols && j < len(items); j++ {
			row = append(row, pad(items[j], colW))
		}
		lines = append(lines, strings.TrimRight(strings.Join(row, ""), " "))
	}
	return strings.Join(lines, "\n")
}

// height is how many screen lines the menu needs without scrolling.
func (mn *menu) height() int {
	h := len(mn.items) + 4 // borders, blank line, hint line
	for i, it := range mn.items {
		if it.header && i > 0 {
			h++ // blank line before a section
		}
	}
	if mn.note != "" {
		h += 2
	}
	return h
}

// menuView draws the menu in at most `lines` screen lines.
func (m *model) menuView(w, lines int) string {
	mn := m.menu
	inner := min(w-4, 60)
	var out []string
	if mn.note != "" {
		out = append(out, warnSt.Render(mn.note), "")
	}
	// Rows available for items, keeping room for borders and the hint line.
	maxRows := max(4, lines-len(out)-4)
	if mn.height() <= lines {
		maxRows = len(mn.items) * 2 // everything fits
	}
	start := 0
	if mn.cursor >= maxRows {
		start = mn.cursor - maxRows + 1
	}
	for i := start; i < len(mn.items) && i < start+maxRows; i++ {
		it := mn.items[i]
		if it.header {
			if i > start {
				out = append(out, "")
			}
			out = append(out, subtleSt.Render(strings.ToUpper(it.label)))
			continue
		}
		hint := subtleSt.Render(it.hint)
		label := "  " + it.label
		if i == mn.cursor {
			label = keySt.Render("▸ ") + selSt.Render(it.label)
		}
		out = append(out, pad(label, inner-lipgloss.Width(hint))+hint)
	}
	if start+maxRows < len(mn.items) {
		out = append(out, subtleSt.Render("  ↓ more"))
	}
	out = append(out, "", subtleSt.Render("↑↓ choose · enter select · esc close"))
	return box(mn.title, strings.Join(out, "\n"), inner+4, true)
}

func (m *model) helpView(w int) string {
	rows := [][2]string{
		{"↑ ↓  j k", "choose speaker (also click)"},
		{"← →  - +", "volume (also scroll)"},
		{"[ ]", "volume in bigger steps"},
		{"enter", "all actions for the speaker"},
		{"space", "play / pause"},
		{"n  b", "next / previous track"},
		{",  .", "back / forward 10 seconds"},
		{"s  R", "shuffle / repeat"},
		{"m", "mute"},
		{"g", "join another speaker's group"},
		{"a", "add a speaker to this group"},
		{"u", "ungroup / remove from group"},
		{"i  e  B", "input · EQ · balance"},
		{"p  1–9", "presets"},
		{"z", "sleep timer"},
		{"c", "rename"},
		{"r", "scan for speakers again"},
		{"q", "quit"},
	}
	inner := min(w-4, 60)
	half := (len(rows) + 1) / 2
	var lines []string
	for i := 0; i < half; i++ {
		left := keySt.Render(pad(rows[i][0], 10)) + rows[i][1]
		line := left
		if j := i + half; j < len(rows) && inner >= 58 {
			line = pad(left, 31) + keySt.Render(pad(rows[j][0], 9)) + rows[j][1]
		}
		lines = append(lines, line)
	}
	if inner < 58 {
		for _, r := range rows[half:] {
			lines = append(lines, keySt.Render(pad(r[0], 10))+r[1])
		}
	}
	lines = append(lines, "", subtleSt.Render("press any key to close"))
	return box("Keys", strings.Join(lines, "\n"), inner+4, true)
}

func (m *model) footer(w int) string {
	if m.message != "" && time.Now().Before(m.messageUntil) {
		if m.messageIsErr {
			return " " + errSt.Render("✕ "+truncate(m.message, w-3))
		}
		return " " + okSt.Render("✓ "+truncate(m.message, w-3))
	}
	var keys []string
	switch {
	case m.input != nil:
		keys = []string{"enter save", "esc cancel"}
	case m.menu != nil:
		keys = []string{"↑↓ choose", "enter select", "esc close"}
	default:
		// Most useful first: narrow terminals show as many as fit.
		keys = []string{"←→ volume", "enter actions", "? keys", "space play"}
		if s := m.selectedSpeaker(); s != nil {
			if s.IsFollower() {
				keys = append(keys, "u remove from group")
			} else if len(m.otherMains(*s)) > 0 {
				keys = append(keys, "g group")
			}
		}
		keys = append(keys, "q quit")
	}
	var parts []string
	used := 1
	for _, k := range keys {
		kw := lipgloss.Width(k) + 3
		if used+kw > w {
			break
		}
		sp := strings.SplitN(k, " ", 2)
		parts = append(parts, keySt.Render(sp[0])+subtleSt.Render(" "+sp[1]))
		used += kw
	}
	return " " + strings.Join(parts, subtleSt.Render(" · "))
}

// ---- box drawing ----------------------------------------------------------------------

// box draws a rounded panel with the title in the top border, lazygit-style.
func box(title, body string, w int, active bool) string {
	bs := borderSt
	ts := subtleSt
	if active {
		bs, ts = activeSt, titleSt
	}
	inner := w - 4
	title = truncate(title, max(1, w-6))
	top := bs.Render("╭─ ") + ts.Render(title) + bs.Render(" "+strings.Repeat("─", max(0, w-5-lipgloss.Width(title)))+"╮")
	var lines []string
	lines = append(lines, top)
	for _, l := range strings.Split(body, "\n") {
		lines = append(lines, bs.Render("│ ")+pad(truncate(l, inner), inner)+bs.Render(" │"))
	}
	lines = append(lines, bs.Render("╰"+strings.Repeat("─", max(0, w-2))+"╯"))
	return strings.Join(lines, "\n")
}

func padHeight(s string, h int) string {
	if n := lipgloss.Height(s); n < h {
		s += strings.Repeat("\n", h-n)
	}
	return s
}

// ---- small helpers -----------------------------------------------------------

func stateIcon(s wiim.Status) string {
	switch s.State {
	case "play":
		return okSt.Render("▶")
	case "loading":
		return okSt.Render("⋯")
	case "pause":
		return subtleSt.Render("⏸")
	}
	return subtleSt.Render("■")
}

func stateLabel(s string) string {
	switch s {
	case "play":
		return "Playing"
	case "loading":
		return "Loading"
	case "pause":
		return "Paused"
	}
	return "Stopped"
}

func volText(s wiim.Status) string {
	if s.Muted {
		return errSt.Render("muted")
	}
	return fmt.Sprintf("%3d", s.Volume)
}

func channelName(ch int) string {
	switch ch {
	case 1:
		return "left"
	case 2:
		return "right"
	}
	return ""
}

func wifiText(rssi string) string {
	var n int
	if _, err := fmt.Sscan(rssi, &n); err != nil || n == 0 {
		return "–"
	}
	q := "weak"
	switch {
	case n >= -55:
		q = "strong"
	case n >= -67:
		q = "good"
	case n >= -75:
		q = "fair"
	}
	return fmt.Sprintf("%s (%d dBm)", q, n)
}

func balanceText(b float64) string {
	switch {
	case b < -0.05:
		return fmt.Sprintf("%.0f%% left", -b*100)
	case b > 0.05:
		return fmt.Sprintf("%.0f%% right", b*100)
	}
	return "centre"
}

func balanceBar(b float64) string {
	pos := int((b + 1) * 4) // 0..8
	return strings.Repeat("─", pos) + "●" + strings.Repeat("─", 8-pos)
}

func shortDuration(d time.Duration) string {
	d = d.Round(time.Minute)
	h, mnt := int(d.Hours()), int(d.Minutes())%60
	switch {
	case h > 0 && mnt > 0:
		return fmt.Sprintf("%d h %d min", h, mnt)
	case h > 0:
		return fmt.Sprintf("%d h", h)
	}
	return fmt.Sprintf("%d min", mnt)
}

func bar(frac float64, width int, fill, empty string) string {
	if width <= 0 {
		return ""
	}
	frac = max(0, min(1, frac))
	n := int(frac*float64(width) + 0.5)
	return barFillSt.Render(strings.Repeat(fill, n)) + barBackSt.Render(strings.Repeat(empty, width-n))
}

func clock(d time.Duration) string {
	d = d.Round(time.Second)
	h, mnt, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, mnt, s)
	}
	return fmt.Sprintf("%d:%02d", mnt, s)
}

func pad(s string, w int) string {
	if gap := w - lipgloss.Width(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

// truncate shortens plain or styled text to w cells.
func truncate(s string, w int) string {
	if w <= 1 || lipgloss.Width(s) <= w {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(w-1).Render(s) + "…"
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
