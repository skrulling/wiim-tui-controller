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
	titleSt   = lipgloss.NewStyle().Bold(true).Foreground(accent)
	subtleSt  = lipgloss.NewStyle().Foreground(subtle)
	selSt     = lipgloss.NewStyle().Bold(true)
	keySt     = lipgloss.NewStyle().Foreground(accent).Bold(true)
	panelSt   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(faint).Padding(0, 2)
	popupSt   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(accent).Padding(0, 2)
	errSt     = lipgloss.NewStyle().Foreground(bad)
	okSt      = lipgloss.NewStyle().Foreground(good)
	barFillSt = lipgloss.NewStyle().Foreground(accent)
	barBackSt = lipgloss.NewStyle().Foreground(faint)
)

func (m *model) View() string {
	w := m.width
	if w == 0 {
		w = 80
	}
	contentW := min(w-2, 72)

	var b strings.Builder

	// Header
	right := fmt.Sprintf("%d speaker%s", len(m.speakers), plural(len(m.speakers)))
	if m.scanning {
		right = "scanning…"
	}
	header := titleSt.Render("◉ WiiM") + strings.Repeat(" ", max(1, contentW-lipgloss.Width(right)-6)) + subtleSt.Render(right)
	b.WriteString(" " + header + "\n\n")

	if len(m.speakers) == 0 {
		if m.scanning {
			b.WriteString(subtleSt.Render("  Looking for WiiM speakers on your network…") + "\n")
		} else {
			b.WriteString("  No WiiM speakers found.\n\n")
			b.WriteString(subtleSt.Render("  Make sure this computer is on the same network, then press r to scan again,\n  or start with --host <speaker IP>.") + "\n")
		}
		b.WriteString("\n" + m.footer(contentW))
		return b.String()
	}

	// Speaker list
	for _, s := range m.speakers {
		if s.IsFollower() {
			continue
		}
		b.WriteString(m.speakerRow(s, contentW) + "\n")
		for _, f := range m.followersOf(s) {
			b.WriteString(m.followerRow(f, contentW) + "\n")
		}
	}
	b.WriteString("\n")

	// Selected speaker
	if s := m.selectedSpeaker(); s != nil {
		b.WriteString(m.detail(*s, contentW) + "\n")
	}

	if m.picker != nil {
		b.WriteString(m.pickerView() + "\n")
	} else if m.showHelp {
		b.WriteString(helpView() + "\n")
	}

	b.WriteString(m.footer(contentW))
	return b.String()
}

func (m *model) speakerRow(s wiim.Speaker, w int) string {
	st := m.state(s.Host)
	marker, name := "  ", s.Name
	if s.Host == m.selected {
		marker = keySt.Render("▸ ")
		name = selSt.Render(name)
	}
	info := ""
	switch {
	case st.err != nil:
		info = errSt.Render("not responding")
	case !st.loaded:
		info = subtleSt.Render("…")
	default:
		info = stateIcon(st.status) + " " + subtleSt.Render(wiim.SourceName(st.status.Mode)) +
			"  " + volText(st.status)
	}
	return " " + marker + pad(name, w-lipgloss.Width(info)-4) + info
}

func (m *model) followerRow(s wiim.Speaker, w int) string {
	st := m.state(s.Host)
	label := "  └ " + s.Name
	if ch := channelName(st.status.Channel); ch != "" && st.loaded {
		label += subtleSt.Render("  " + ch)
	}
	info := ""
	if st.err != nil {
		info = errSt.Render("not responding")
	} else if st.loaded {
		info = volText(st.status)
	}
	return " " + subtleSt.Render(pad(label, w-lipgloss.Width(info)-2)) + info
}

func (m *model) detail(s wiim.Speaker, w int) string {
	st := m.state(s.Host)
	inner := w - 6
	var lines []string

	if !st.loaded {
		lines = append(lines, subtleSt.Render("Connecting…"))
		return panelSt.Width(w - 2).Render(strings.Join(lines, "\n"))
	}

	title, artist := st.meta.Title, st.meta.Artist
	if album := st.meta.Album; album != "" && artist != "" {
		artist += " · " + album
	}
	if title == "" {
		if st.status.State == "stop" || st.status.Mode == 0 {
			title = subtleSt.Render("Nothing playing")
		} else {
			title = wiim.SourceName(st.status.Mode)
		}
	}
	lines = append(lines, selSt.Render(truncate(title, inner)))
	if artist != "" {
		lines = append(lines, subtleSt.Render(truncate(artist, inner)))
	}
	lines = append(lines, "")

	// Playback line with progress
	stateLine := stateIcon(st.status) + " " + stateLabel(st.status.State) + subtleSt.Render(" · "+wiim.SourceName(st.status.Mode))
	if st.status.Duration > 0 {
		pos := fmt.Sprintf("%s / %s", clock(st.status.Position), clock(st.status.Duration))
		stateLine = pad(stateLine, inner-lipgloss.Width(pos)) + subtleSt.Render(pos)
		lines = append(lines, stateLine)
		lines = append(lines, bar(float64(st.status.Position)/float64(st.status.Duration), inner, "━", "─"))
	} else {
		lines = append(lines, stateLine)
	}
	lines = append(lines, "")

	// Volume
	label := "Volume "
	val := fmt.Sprintf(" %3d", st.status.Volume)
	if st.status.Muted {
		val = errSt.Render(" muted")
	}
	barW := inner - lipgloss.Width(label) - lipgloss.Width(val)
	frac := float64(st.status.Volume) / 100
	vbar := bar(frac, barW, "█", "░")
	if st.status.Muted {
		vbar = barBackSt.Render(strings.Repeat("░", max(0, barW)))
	}
	lines = append(lines, label+vbar+val)

	return panelSt.Width(w - 2).Render(strings.Join(lines, "\n"))
}

func (m *model) pickerView() string {
	p := m.picker
	var lines []string
	lines = append(lines, titleSt.Render(p.title), "")
	start := 0
	const maxRows = 10
	if p.cursor >= maxRows {
		start = p.cursor - maxRows + 1
	}
	for i := start; i < len(p.items) && i < start+maxRows; i++ {
		it := p.items[i]
		line := "  " + it.label
		if it.detail != "" {
			line += subtleSt.Render("  " + it.detail)
		}
		if i == p.cursor {
			line = keySt.Render("▸ ") + selSt.Render(it.label)
			if it.detail != "" {
				line += subtleSt.Render("  " + it.detail)
			}
		}
		lines = append(lines, line)
	}
	lines = append(lines, "", subtleSt.Render("↑↓ choose · enter select · esc close"))
	return popupSt.Render(strings.Join(lines, "\n"))
}

func helpView() string {
	rows := [][2]string{
		{"↑ ↓", "choose speaker"},
		{"← →  or  - +", "volume down / up"},
		{"[ ]  or  H L", "volume in bigger steps"},
		{"m", "mute / unmute"},
		{"space", "play / pause"},
		{"n  b", "next / previous track"},
		{"1–9", "play preset"},
		{"p", "list presets"},
		{"i", "switch input"},
		{"e", "EQ preset"},
		{"r", "scan for speakers again"},
		{"q", "quit"},
	}
	var lines []string
	lines = append(lines, titleSt.Render("Keys"), "")
	for _, r := range rows {
		lines = append(lines, keySt.Render(pad(r[0], 16))+r[1])
	}
	lines = append(lines, "", subtleSt.Render("press any key to close"))
	return popupSt.Render(strings.Join(lines, "\n"))
}

func (m *model) footer(w int) string {
	if m.message != "" && time.Now().Before(m.messageUntil) {
		if m.messageIsErr {
			return " " + errSt.Render("✕ "+truncate(m.message, w-3))
		}
		return " " + okSt.Render("✓ "+truncate(m.message, w-3))
	}
	keys := []string{"←→ volume", "space play/pause", "m mute", "? all keys", "q quit"}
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

func truncate(s string, w int) string {
	if w <= 1 || lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > w-1 {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
