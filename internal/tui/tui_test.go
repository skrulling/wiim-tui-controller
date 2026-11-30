package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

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
	h := &harness{t: t, m: newModel(wiim.NewClient(), Options{Hosts: c.Hosts()})}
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
	case tickMsg:
		return // don't loop on the refresh timer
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
	h.expectView("1 Speakers", "2 Now playing", "Test Song", "Stereo pair main speaker")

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
	h.key("right", "right")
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
