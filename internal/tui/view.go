package tui

import (
	"fmt"
	"strconv"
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
	// The top line shows the latest confirmation or error, so the key bar at
	// the bottom never disappears.
	right := subtleSt.Render(fmt.Sprintf("%d speaker%s", len(m.speakers), plural(len(m.speakers))))
	if m.scanning {
		right = subtleSt.Render("scanning…")
	}
	if m.message != "" && time.Now().Before(m.messageUntil) {
		if m.messageIsErr {
			right = errSt.Render("✕ " + truncate(m.message, w-12))
		} else {
			right = okSt.Render("✓ " + truncate(m.message, w-12))
		}
	}
	header := titleSt.Render("◉ WiiM") + strings.Repeat(" ", max(1, w-lipgloss.Width(right)-8)) + right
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
		m.writeFooter(&b, w)
		return b.String()
	}

	// Top: speakers and player, side by side when there's room.
	sel := m.selectedSpeaker()
	title := func(p int) string { return fmt.Sprintf("%d %s", p+1, panelNames[p]) }
	var top string
	if w >= 90 {
		lw := max(34, w*2/5)
		list := m.listBody(lw - 4)
		np := m.nowPlayingBody(sel, w-lw-4, m.playerExtras(sel, w, ""))
		h := max(lipgloss.Height(list), lipgloss.Height(np))
		top = lipgloss.JoinHorizontal(lipgloss.Top,
			box(title(panelSpeakers), padHeight(list, h), lw, m.focus == panelSpeakers),
			box(title(panelPlayer), padHeight(np, h), w-lw, m.focus == panelPlayer))
		m.panelRects[panelSpeakers] = rect{0, 1, lw, h + 2}
		m.panelRects[panelPlayer] = rect{lw, 1, w - lw, h + 2}
	} else {
		list := box(title(panelSpeakers), m.listBody(w-4), w, m.focus == panelSpeakers)
		np := box(title(panelPlayer), m.nowPlayingBody(sel, w-4, m.playerExtras(sel, w, list)), w, m.focus == panelPlayer)
		top = list + "\n" + np
		m.panelRects[panelSpeakers] = rect{0, 1, w, lipgloss.Height(list)}
		m.panelRects[panelPlayer] = rect{0, 1 + lipgloss.Height(list), w, lipgloss.Height(np)}
	}
	m.panelRects[panelSettings] = rect{}

	// A long menu gets the whole screen rather than scrolling in a sliver.
	if m.menu != nil {
		screenH := m.height
		if screenH == 0 {
			screenH = 40
		}
		avail := screenH - 1 - lipgloss.Height(top) - 1
		if need := m.menu.height(); need > avail && need > 12 {
			b.WriteString(m.menuView(w, screenH-2) + "\n")
			m.writeFooter(&b, w)
			return b.String()
		}
		b.WriteString(top + "\n")
		b.WriteString(m.menuView(w, avail) + "\n")
		m.writeFooter(&b, w)
		return b.String()
	}
	b.WriteString(top + "\n")

	// Bottom: a pop-up if one is open, otherwise the Settings panel.
	switch {
	case m.input != nil:
		b.WriteString(box(m.input.title, m.input.field.View()+"\n\n"+subtleSt.Render("enter save · esc cancel"), w, true) + "\n")
	case sel != nil:
		settings := box(title(panelSettings)+" · "+sel.Name, m.settingsBody(*sel, w-4), w, m.focus == panelSettings)
		m.panelRects[panelSettings] = rect{0, 1 + lipgloss.Height(top), w, lipgloss.Height(settings)}
		b.WriteString(settings + "\n")
	}

	m.writeFooter(&b, w)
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

// playerExtras is how many optional rows the Player panel can show (the
// quality line, then up to two rows of bars) with everything still fitting
// the terminal. stackedList is the Speakers box when it sits above the Player.
func (m *model) playerExtras(sel *wiim.Speaker, w int, stackedList string) int {
	if m.height == 0 {
		return 3
	}
	used := 2 + 2 + 6 // header and key bar, Player borders, its fixed lines
	if sel != nil {
		used += lipgloss.Height(m.settingsBody(*sel, w-4)) + 2
	}
	if stackedList != "" {
		used += lipgloss.Height(stackedList)
	}
	return max(0, min(3, m.height-used))
}

// nowPlayingBody draws the Player panel with `extras` optional rows (see playerExtras).
func (m *model) nowPlayingBody(sel *wiim.Speaker, w, extras int) string {
	if sel == nil {
		return ""
	}
	leader := m.leaderOf(*sel)
	lst := m.state(leader.Host)
	st := m.state(sel.Host)
	if !lst.loaded {
		return subtleSt.Render("Connecting…")
	}

	barRows := max(0, extras-1)
	// Album art on the left when there's room: a square of h rows, 2h cells.
	textW, artH := w, 0
	if w >= 60 {
		artH = 6 + extras // as tall as the text beside it
		textW = w - artH*2 - 2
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
	lines = append(lines, selSt.Render(truncate(title, textW)))
	lines = append(lines, subtleSt.Render(truncate(artist, textW)))
	quality := ""
	if lst.status.State != "stop" {
		quality = qualityText(lst.meta)
	}
	if extras > 0 {
		lines = append(lines, subtleSt.Render(truncate(quality, textW)))
	}
	if barRows > 0 {
		lines = append(lines, strings.Split(m.barsView(textW, barRows), "\n")...)
	}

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
		line = truncate(line, textW-lipgloss.Width(pos)-1)
		lines = append(lines, pad(line, textW-lipgloss.Width(pos))+subtleSt.Render(pos))
		lines = append(lines, bar(float64(lst.status.Position)/float64(lst.status.Duration), textW, "━", "─"))
	} else {
		lines = append(lines, truncate(line, textW), "")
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
	bw := textW - lipgloss.Width(label) - lipgloss.Width(val)
	vbar := bar(float64(st.status.Volume)/100, bw, "█", "░")
	if st.status.Muted {
		vbar = barBackSt.Render(strings.Repeat("░", max(0, bw)))
	}
	lines = append(lines, label+vbar+val)

	text := strings.Join(lines, "\n")
	if artH == 0 {
		return text
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, m.artView(artH*2, artH), "  ", text)
}

// qualityText is e.g. "16-bit · 44.1 kHz · 320 kbps", from what the source reports.
func qualityText(meta wiim.MetaInfo) string {
	var parts []string
	if n, err := strconv.Atoi(meta.BitDepth); err == nil && n > 0 {
		parts = append(parts, fmt.Sprintf("%d-bit", n))
	}
	if n, err := strconv.Atoi(meta.SampleRate); err == nil && n > 0 {
		khz := strconv.FormatFloat(float64(n)/1000, 'f', -1, 64)
		parts = append(parts, khz+" kHz")
	}
	if n, err := strconv.Atoi(meta.BitRate); err == nil && n > 0 {
		parts = append(parts, fmt.Sprintf("%d kbps", n))
	}
	return strings.Join(parts, " · ")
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

type keyHint struct {
	key, label string
	press      string // key sent when the hint is clicked ("" = not clickable)
}

// writeFooter adds the key bar and remembers where its hints are, so they
// can be clicked (btop-style).
func (m *model) writeFooter(b *strings.Builder, w int) {
	m.footerY = strings.Count(b.String(), "\n")
	m.footerHits = nil

	var keys, tail []keyHint
	switch {
	case m.input != nil:
		keys = []keyHint{{"enter", "save", "enter"}, {"esc", "cancel", "esc"}}
	case m.menu != nil:
		keys = []keyHint{{"↑↓", "choose", ""}, {"enter", "select", "enter"}, {"esc", "close", "esc"}}
	default:
		// The focused panel's keys first, most useful first.
		switch m.focus {
		case panelSpeakers:
			keys = []keyHint{{"↑↓", "speaker", ""}, {"enter", "actions", "enter"}, {"space", "play", "space"}, {"+/-", "volume", ""}}
			if s := m.selectedSpeaker(); s != nil && !s.IsFollower() && s.Has(wiim.FeatureGroup) && len(m.otherMains(*s)) > 0 {
				keys = append(keys, keyHint{"g", "group", "g"})
			}
		case panelPlayer:
			keys = []keyHint{{"enter", "play/pause", "enter"}, {"↑↓", "volume", ""}, {",/.", "seek", ""},
				{"n", "next", "n"}, {"b", "previous", "b"}}
			if s := m.selectedSpeaker(); s == nil || m.leaderOf(*s).Has(wiim.FeaturePlayMode) {
				keys = append(keys, keyHint{"s", "shuffle", "s"}, keyHint{"R", "repeat", "R"})
			}
		case panelSettings:
			keys = []keyHint{{"↑↓", "setting", ""}, {"enter", "change", "enter"}}
		}
		// Always keep the way to move between panels and to see every key.
		tail = []keyHint{{"←→", "panels", "tab"}, {"?", "keys", "?"}, {"q", "quit", "q"}}
	}

	width := func(list []keyHint) int {
		n := 0
		for _, k := range list {
			n += lipgloss.Width(k.key) + 1 + lipgloss.Width(k.label) + 3
		}
		return n
	}
	for len(tail) > 0 && width(tail) > w-2 {
		tail = tail[:len(tail)-1]
	}
	var shown []keyHint
	for _, k := range keys {
		if width(append(shown, k)) > w-1-width(tail) {
			break
		}
		shown = append(shown, k)
	}

	x := 1
	var parts []string
	for _, k := range append(shown, tail...) {
		text := k.key + " " + k.label
		if k.press != "" {
			m.footerHits = append(m.footerHits, footerHit{x0: x, x1: x + lipgloss.Width(text), press: k.press})
		}
		parts = append(parts, keySt.Render(k.key)+subtleSt.Render(" "+k.label))
		x += lipgloss.Width(text) + 3
	}
	b.WriteString(" " + strings.Join(parts, subtleSt.Render(" · ")))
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
