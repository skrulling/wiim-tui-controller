package tui

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/skrulling/wiim-tui-controller/internal/wiim"
	"github.com/skrulling/wiim-tui-controller/internal/wiimtest"
)

// harness drives the model like Bubble Tea would, but synchronously.
type harness struct {
	t *testing.T
	m *model
	n int
}

func newHarness(t *testing.T, c *wiimtest.Cluster) *harness {
	refreshEvery, groupSettle = time.Millisecond, time.Millisecond
	t.Cleanup(func() { refreshEvery, groupSettle = 2*time.Second, 3*time.Second })
	client := wiim.NewClient()
	for host, addr := range c.UPnPAddrs() {
		client.SetUPnPAddress(host, addr)
	}
	h := &harness{t: t, m: newModel(client, Options{Hosts: c.Hosts()})}
	h.m.Update(tea.WindowSizeMsg{Width: 110, Height: 40})
	h.run(h.m.Init())
	return h
}

func (h *harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	switch msg := msg.(type) {
	case nil:
		return
	case tea.BatchMsg:
		for _, c := range msg {
			h.run(c)
		}
		return
	case tickMsg, barsMsg:
		return // don't loop on the refresh timer or the animation
	}
	if strings.Contains(fmt.Sprintf("%T", msg), "cursor.") {
		return // text cursor blinking
	}
	h.n++
	if h.n > 500 {
		h.t.Fatal("too many messages")
	}
	_, next := h.m.Update(msg)
	h.run(next)
}

func (h *harness) key(keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "space":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		_, cmd := h.m.Update(msg)
		h.run(cmd)
	}
}

func (h *harness) selectName(name string) {
	for _, s := range h.m.speakers {
		if s.Name == name {
			h.m.selected = s.Host
			return
		}
	}
	h.t.Fatalf("no speaker %q in %v", name, h.rowNames())
}

func (h *harness) rowNames() []string {
	var out []string
	for _, s := range h.m.rows() {
		n := s.Name
		if s.IsFollower() {
			n = "└" + n
		}
		out = append(out, n)
	}
	return out
}

func (h *harness) expectRows(want ...string) {
	h.t.Helper()
	if got := strings.Join(h.rowNames(), ","); got != strings.Join(want, ",") {
		h.t.Fatalf("rows = %s, want %s", got, strings.Join(want, ","))
	}
}

func (h *harness) expectView(parts ...string) {
	h.t.Helper()
	v := h.m.View()
	for _, p := range parts {
		if !strings.Contains(v, p) {
			h.t.Fatalf("view is missing %q:\n%s", p, v)
		}
	}
}

func TestGroupingFlows(t *testing.T) {
	c := wiimtest.New(t, "Kitchen", "Living Room", "Living Room R")
	c.Pair("Living Room", "Living Room R")
	c.Get("Living Room").State = "play"
	h := newHarness(t, c)

	h.expectRows("Kitchen", "Living Room", "└Living Room R")
	h.selectName("Living Room")
	h.expectView("1 Speakers", "2 Player", "Test Song", "Stereo pair main speaker")

	// Kitchen joins the living room group.
	h.selectName("Kitchen")
	h.key("g")
	if h.m.menu == nil || !strings.Contains(h.m.menuView(100, 40), "Living Room") {
		t.Fatalf("join menu not shown: %+v", h.m.menu)
	}
	h.key("enter")
	if c.Get("Kitchen").Leader != c.Get("Living Room") {
		t.Fatal("Kitchen didn't join Living Room")
	}
	h.expectRows("Living Room", "└Living Room R", "└Kitchen")

	// A follower's own volume goes through the main speaker.
	h.selectName("Kitchen")
	h.key("+", "+")
	if v := c.Get("Kitchen").Volume; v != 24 {
		t.Fatalf("Kitchen volume = %d, want 24", v)
	}
	if v := c.Get("Living Room").Volume; v != 20 {
		t.Fatalf("Living Room volume changed to %d", v)
	}

	// Remove Kitchen again, after confirming.
	h.key("u")
	h.expectView("Remove Kitchen from the group?")
	h.key("enter")
	if c.Get("Kitchen").Leader != nil {
		t.Fatal("Kitchen is still grouped")
	}
	h.expectRows("Kitchen", "Living Room", "└Living Room R")

	// Ungrouping a stereo pair warns first; Esc cancels.
	h.selectName("Living Room")
	h.key("u")
	h.expectView("splits the stereo pair")
	h.key("esc")
	if c.Get("Living Room R").Leader == nil {
		t.Fatal("cancel still ungrouped")
	}
	h.key("u", "enter")
	if c.Get("Living Room R").Leader != nil {
		t.Fatal("stereo pair not ungrouped")
	}
	h.expectRows("Kitchen", "Living Room", "Living Room R")
}

func TestSpeakerSettings(t *testing.T) {
	c := wiimtest.New(t, "Kitchen", "Office")
	h := newHarness(t, c)
	h.selectName("Kitchen")
	k := c.Get("Kitchen")

	// Sleep timer: Off, 15, 30 → pick 30 min.
	h.key("z", "down", "down", "enter")
	if k.Shutdown != 1800 {
		t.Fatalf("sleep = %d s, want 1800", k.Shutdown)
	}

	// Shuffle on (fake starts with no shuffle, no repeat).
	h.key("s")
	if k.Loop != 3 {
		t.Fatalf("loop = %d, want 3 (shuffle, no repeat)", k.Loop)
	}

	// Play / pause.
	h.key("space")
	if k.State != "play" {
		t.Fatalf("state = %s, want play", k.State)
	}

	// Rename through the text prompt.
	h.key("c")
	if h.m.input == nil {
		t.Fatal("rename prompt not shown")
	}
	h.m.input.field.SetValue("Den")
	h.key("enter")
	if k.Name != "Den" {
		t.Fatalf("name = %q, want Den", k.Name)
	}
	h.expectRows("Den", "Office")

	// The Enter menu lists actions with their keys, and keys work inside it.
	h.selectName("Den")
	h.key("enter")
	h.expectView("PLAYBACK", "GROUP", "SPEAKER", "Sleep timer…", "Join another speaker's group…")
	h.key("m")
	if !k.Muted || h.m.menu != nil {
		t.Fatal("m inside the menu didn't mute and close it")
	}
}

func TestPanels(t *testing.T) {
	c := wiimtest.New(t, "Kitchen", "Office")
	h := newHarness(t, c)
	h.selectName("Kitchen")
	k := c.Get("Kitchen")
	h.expectView("←→ panels", "? keys")

	// → and ← move between panels (lazygit), wrapping around.
	h.key("right")
	if h.m.focus != panelPlayer {
		t.Fatalf("→: focus = %d, want player", h.m.focus)
	}
	h.key("left", "left")
	if h.m.focus != panelSettings {
		t.Fatalf("← ←: focus = %d, want settings (wrapped)", h.m.focus)
	}
	h.key("esc")
	if h.m.focus != panelSpeakers {
		t.Fatalf("esc: focus = %d, want speakers", h.m.focus)
	}

	// 2 → Player: enter plays, ↑ is volume, . seeks forward.
	h.key("2")
	h.expectView("enter play/pause", ",/. seek")
	h.key("enter")
	if k.State != "play" {
		t.Fatalf("enter in player: state = %s", k.State)
	}
	h.key("up")
	if k.Volume != 22 {
		t.Fatalf("↑ in player: volume = %d, want 22", k.Volume)
	}
	before := len(c.Log)
	h.key(".")
	if !strings.Contains(strings.Join(c.Log[before:], "|"), "setPlayerCmd:seek:70") {
		t.Fatalf(". didn't seek to 70 s: %v", c.Log[before:])
	}

	// 3 → Settings: ↓ to Sleep timer, enter opens the choices, pick 15 min.
	h.key("3")
	h.expectView("3 Settings · Kitchen", "Sleep timer", "Model")
	for h.m.settings(*h.m.selectedSpeaker())[h.m.settingCursor].label != "Sleep timer" {
		h.key("down")
	}
	h.key("enter")
	h.expectView("Sleep timer", "15 min")
	h.key("down", "enter")
	if k.Shutdown != 900 {
		t.Fatalf("sleep timer: %d s, want 900", k.Shutdown)
	}

	// ? lists the keys for this panel and runs the chosen one.
	h.key("?")
	h.expectView("Keys · Settings", "Change sleep timer")
	var labels []string
	for _, it := range h.m.menu.items {
		labels = append(labels, it.label)
	}
	for _, want := range []string{"Go to Player", "Join another speaker's group…", "Quit"} {
		if !strings.Contains(strings.Join(labels, "|"), want) {
			t.Fatalf("? menu is missing %q", want)
		}
	}
	for h.m.menu.items[h.m.menu.cursor].label != "Louder" {
		h.key("down")
	}
	h.key("enter")
	if k.Volume != 24 || h.m.menu != nil {
		t.Fatalf("? menu → Louder: volume %d, menu open %v", k.Volume, h.m.menu != nil)
	}

	// Tab cycles to Speakers, where ↓ picks the next speaker.
	h.key("tab")
	if h.m.focus != panelSpeakers {
		t.Fatalf("tab: focus = %d", h.m.focus)
	}
	h.key("down")
	if h.m.selectedSpeaker().Name != "Office" {
		t.Fatalf("↓ in speakers selected %s", h.m.selectedSpeaker().Name)
	}

	// Clicking a panel focuses it; clicking a speaker row selects it.
	h.m.View()
	r := h.m.panelRects[panelPlayer]
	h.m.Update(tea.MouseMsg{X: r.x + 3, Y: r.y + 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if h.m.focus != panelPlayer {
		t.Fatal("click didn't focus the player")
	}
	r = h.m.panelRects[panelSpeakers]
	h.m.Update(tea.MouseMsg{X: r.x + 3, Y: r.y + 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if h.m.focus != panelSpeakers || h.m.selectedSpeaker().Name != "Kitchen" {
		t.Fatalf("click on first row: focus %d, selected %s", h.m.focus, h.m.selectedSpeaker().Name)
	}

	// Clicking "? keys" in the bottom bar opens the key menu.
	h.m.View()
	var hit *footerHit
	for i := range h.m.footerHits {
		if h.m.footerHits[i].press == "?" {
			hit = &h.m.footerHits[i]
		}
	}
	if hit == nil {
		t.Fatal("no clickable ? hint")
	}
	h.m.Update(tea.MouseMsg{X: hit.x0, Y: h.m.footerY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if h.m.menu == nil || !strings.HasPrefix(h.m.menu.title, "Keys") {
		t.Fatal("clicking ? keys didn't open the key menu")
	}
}

func TestLayouts(t *testing.T) {
	c := wiimtest.New(t, "Kitchen", "Living Room", "Living Room R")
	c.Pair("Living Room", "Living Room R")
	h := newHarness(t, c)
	h.selectName("Living Room")
	for _, w := range []int{120, 80, 50} {
		h.m.Update(tea.WindowSizeMsg{Width: w, Height: 40})
		v := h.m.View()
		for i, line := range strings.Split(v, "\n") {
			if lw := lipglossWidth(line); lw > w {
				t.Errorf("width %d: line %d is %d wide: %q", w, i, lw, line)
			}
		}
		if testing.Verbose() {
			fmt.Printf("--- width %d ---\n%s\n", w, v)
		}
	}
	// Pop-ups must fit narrow screens too.
	for _, open := range []string{"?", "enter", "z"} {
		h.m.Update(tea.WindowSizeMsg{Width: 50, Height: 30})
		h.key(open)
		for i, line := range strings.Split(h.m.View(), "\n") {
			if lw := lipglossWidth(line); lw > 50 {
				t.Errorf("%q pop-up: line %d is %d wide", open, i, lw)
			}
		}
		if testing.Verbose() {
			fmt.Printf("--- %q at width 50 ---\n%s\n", open, h.m.View())
		}
		h.key("esc")
	}
}

func lipglossWidth(s string) int { return lipgloss.Width(s) }

func TestAlbumArtAndBars(t *testing.T) {
	c := wiimtest.New(t, "Kitchen")
	c.Get("Kitchen").State = "play"
	h := newHarness(t, c)
	m := h.m

	// The cover was downloaded and is drawn next to the track.
	url := m.artURL()
	if !strings.HasSuffix(url, "/art.png") || m.art.images[url] == nil {
		t.Fatalf("art not loaded: url=%q images=%v", url, m.art.images)
	}
	view := m.View()
	for _, want := range []string{"▀", "Test Song", "16-bit · 44.1 kHz · 320 kbps"} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}

	// The bars move while playing…
	if !m.bars.running {
		t.Fatal("bars not started while playing")
	}
	for range 10 {
		m.stepBars()
	}
	peak := 0.0
	for _, l := range m.bars.level {
		peak = max(peak, l)
	}
	if peak == 0 {
		t.Fatal("bars didn't move while playing")
	}

	// …and fall and stop ticking once the music stops.
	m.state(m.selected).status.State = "pause"
	var cmd tea.Cmd = func() tea.Msg { return nil }
	for i := 0; cmd != nil; i++ {
		if i > 100 {
			t.Fatal("bars never stopped")
		}
		cmd = m.stepBars()
	}
	if m.bars.running {
		t.Error("still marked running")
	}

	// Narrow screens skip the art; stopped speakers show no cover.
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 40})
	if strings.Contains(m.View(), "▀") {
		t.Error("art drawn on a narrow screen")
	}
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 40})
	m.state(m.selected).status.State = "stop"
	if m.artURL() != "" || !strings.Contains(m.View(), "♪") {
		t.Error("stopped speaker should show the placeholder")
	}
}

func TestRenderArtColours(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(old)

	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			c := color.RGBA{255, 0, 0, 255}
			if y >= 4 {
				c = color.RGBA{0, 0, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	out := renderArt(img, 2, 1) // one row: red top pixels, blue bottom pixels
	if !strings.Contains(out, "38;2;255;0;0") || !strings.Contains(out, "48;2;0;0;255") {
		t.Errorf("unexpected colours: %q", out)
	}
	if lipgloss.Width(out) != 2 {
		t.Errorf("width %d, want 2", lipgloss.Width(out))
	}
}

func TestFailedArtIsRetried(t *testing.T) {
	c := wiimtest.New(t, "Kitchen")
	c.Get("Kitchen").State = "play"
	h := newHarness(t, c)
	m := h.m
	url := m.artURL()

	// Pretend the download failed: no retry straight away…
	delete(m.art.images, url)
	m.gotArt(artMsg{url: url})
	if m.ensureArt() != nil {
		t.Fatal("retried a failed cover immediately")
	}
	// …but once artRetry has passed, it downloads again.
	m.art.failed[url] = time.Now().Add(-artRetry - time.Second)
	h.run(m.ensureArt())
	if m.art.images[url] == nil {
		t.Fatal("cover not downloaded on retry")
	}
	if _, still := m.art.failed[url]; still {
		t.Error("success should clear the failure")
	}
}

// Optional Player rows give way so the whole screen fits small terminals.
func TestPlayerFitsShortTerminals(t *testing.T) {
	c := wiimtest.New(t, "Living Room", "Living Room R")
	c.Pair("Living Room", "Living Room R")
	c.Get("Living Room").State = "play"
	h := newHarness(t, c)
	for _, size := range [][2]int{{80, 24}, {110, 24}, {80, 30}, {110, 30}, {110, 40}} {
		h.m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := strings.TrimSuffix(h.m.View(), "\n")
		if got := strings.Count(view, "\n") + 1; got > size[1] {
			t.Errorf("%dx%d: view is %d lines:\n%s", size[0], size[1], got, view)
		}
		if !strings.Contains(view, "◉ WiiM") || !strings.Contains(view, "Volume") {
			t.Errorf("%dx%d: header or volume missing:\n%s", size[0], size[1], view)
		}
	}
	// With room to spare, the extras come back.
	if v := h.m.View(); !strings.Contains(v, "44.1 kHz") {
		t.Errorf("quality line missing on a tall screen:\n%s", v)
	}
}

func TestBasicSpeaker(t *testing.T) {
	c := wiimtest.New(t, "Kitchen")
	ap := c.AddBasic(t, "Big Boi")
	ap.State = "play"
	h := newHarness(t, c)
	h.expectRows("Big Boi", "Kitchen")

	h.selectName("Big Boi")
	h.run(h.m.ensureArt())
	h.expectView("Basic & Song", "UPnP Artist", "24-bit · 48 kHz", "basic: playback and volume", "LinkPlay speaker", "▀")

	// Only playback and volume are offered.
	var labels []string
	for _, a := range h.m.actions(*h.m.selectedSpeaker()) {
		labels = append(labels, a.label)
	}
	got := strings.Join(labels, ",")
	if got != "Pause,Next track,Previous track,Forward 10 s,Back 10 s,Mute" {
		t.Errorf("actions: %s", got)
	}
	if strings.Contains(h.m.View(), "g group") || strings.Contains(h.m.View(), "shuffle") {
		t.Error("key bar offers grouping or shuffle for a basic speaker")
	}

	// They work.
	h.key("+", "m", "space")
	if ap.Volume != 22 || !ap.Muted || ap.State != "pause" {
		t.Errorf("vol %d muted %v state %s", ap.Volume, ap.Muted, ap.State)
	}
	// Keys for things it can't do do nothing.
	before := len(c.Log)
	h.key("g", "i", "e", "z")
	if h.m.menu != nil {
		t.Errorf("menu opened: %s", h.m.menu.title)
	}
	for _, l := range c.Log[before:] {
		if !strings.Contains(l, "UPnP:") && !strings.Contains(l, "getPlayerStatus") && !strings.Contains(l, "getMetaInfo") {
			t.Errorf("unexpected request %q", l)
		}
	}

	// A WiiM can't be grouped with it.
	h.selectName("Kitchen")
	h.key("g")
	if h.m.menu != nil {
		t.Errorf("join menu offered for a basic speaker: %s", h.m.menuView(100, 40))
	}
}

func TestMkIISpeakers(t *testing.T) {
	c := wiimtest.New(t, "Kitchen")
	c.AddMkII(t, "Big Boi")
	c.AddMkII(t, "Tak Øst")
	c.AddMkII(t, "Tak Sør")
	c.Join("Tak Øst", "Big Boi")
	c.Get("Big Boi").State = "play"
	h := newHarness(t, c)

	// Grouped like WiiMs, which UPnP alone couldn't show.
	h.expectRows("Big Boi", "└Tak Øst", "Kitchen", "Tak Sør")
	h.selectName("Big Boi")
	h.expectView("A10MkII Speaker", "Leads a group of 2", "Sleep timer", "1.56.637743")

	var labels []string
	for _, st := range h.m.settings(*h.m.selectedSpeaker()) {
		labels = append(labels, st.label)
	}
	if got := strings.Join(labels, ","); got != "Name,Group,Input,Sleep timer,Restart" {
		t.Errorf("settings: %s", got)
	}

	// No EQ, presets, balance, shuffle or status light.
	for _, a := range h.m.actions(*h.m.selectedSpeaker()) {
		for _, bad := range []string{"EQ", "Presets", "Balance", "Shuffle", "Repeat", "Status light"} {
			if strings.HasPrefix(a.label, bad) {
				t.Errorf("offered %q", a.label)
			}
		}
	}

	// Tak Sør can join Big Boi's group, but not the WiiM's.
	h.selectName("Tak Sør")
	h.key("g")
	if h.m.menu == nil {
		t.Fatal("no join menu")
	}
	menu := h.m.menuView(100, 40)
	if !strings.Contains(menu, "Big Boi") || strings.Contains(menu, "Kitchen") {
		t.Errorf("join menu:\n%s", menu)
	}
	h.key("enter")
	if c.Get("Tak Sør").Leader != c.Get("Big Boi") {
		t.Fatal("Tak Sør didn't join")
	}
	h.expectRows("Big Boi", "└Tak Øst", "└Tak Sør", "Kitchen")

	// A follower's volume goes to its own UPnP renderer.
	h.selectName("Tak Øst")
	h.key("+")
	if v := c.Get("Tak Øst").Volume; v != 22 {
		t.Errorf("Tak Øst volume %d", v)
	}
}

func TestFirmwareText(t *testing.T) {
	for in, want := range map[string]string{
		"Linkplay.5.2.829446":                               "5.2.829446",
		"audiopro_c20-user 1.56 1.56 1.56.634269 test-keys": "1.56.634269",
		"": "",
	} {
		if got := firmwareText(in); got != want {
			t.Errorf("firmwareText(%q) = %q, want %q", in, got, want)
		}
	}
}
