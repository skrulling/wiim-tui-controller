package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/skrulling/wiim-tui-controller/internal/wiim"
)

// action is something you can do to the selected speaker. The same list
// drives the keyboard shortcuts, the Enter menu and the help screen.
type action struct {
	section string
	keys    []string // first one is shown
	label   string
	run     func() tea.Cmd
}

// menu is a pop-up list: the action menu, pickers and confirmations.
type menu struct {
	title  string
	note   string // shown under the title (e.g. a warning)
	items  []menuItem
	cursor int
}

type menuItem struct {
	label  string
	hint   string // shortcut key or detail, right-aligned
	header bool   // section title, not selectable
	run    func() tea.Cmd
}

// ---- actions for a speaker --------------------------------------------------

func (m *model) actions(s wiim.Speaker) []action {
	leader := m.leaderOf(s)
	st := m.state(s.Host)
	lst := m.state(leader.Host).status
	follower := s.IsFollower() && leader.Host != s.Host
	var out []action
	add := func(section, label string, run func() tea.Cmd, keys ...string) {
		out = append(out, action{section: section, keys: keys, label: label, run: run})
	}

	// Playback always goes to the group's main speaker.
	pb := "Playback"
	if follower {
		pb = "Playback (" + leader.Name + ")"
	}
	playLabel := "Play"
	if lst.Playing() {
		playLabel = "Pause"
	}
	add(pb, playLabel, func() tea.Cmd { return m.togglePlay(leader) }, "space")
	add(pb, "Next track", func() tea.Cmd {
		return m.act(leader.Host, "Next track", func(ctx context.Context) error { return m.c.Next(ctx, leader.Host) })
	}, "n", ">")
	add(pb, "Previous track", func() tea.Cmd {
		return m.act(leader.Host, "Previous track", func(ctx context.Context) error { return m.c.Prev(ctx, leader.Host) })
	}, "b", "<")
	if lst.Duration > 0 {
		add(pb, "Forward 10 s", func() tea.Cmd { return m.seek(leader, seekStep) }, ".")
		add(pb, "Back 10 s", func() tea.Cmd { return m.seek(leader, -seekStep) }, ",")
	}
	if leader.Has(wiim.FeaturePlayMode) {
		shuffle, repeat := wiim.PlayMode(lst.Loop)
		shuffleLabel := "Shuffle on"
		if shuffle {
			shuffleLabel = "Shuffle off"
		}
		add(pb, shuffleLabel, func() tea.Cmd { return m.setPlayMode(leader, !shuffle, repeat) }, "s")
		add(pb, "Repeat: "+repeat+" → "+nextRepeat(repeat), func() tea.Cmd {
			return m.setPlayMode(leader, shuffle, nextRepeat(repeat))
		}, "R")
	}
	if leader.Has(wiim.FeaturePresets) {
		add(pb, "Presets…", func() tea.Cmd { return m.openPresets(leader) }, "p")
	}

	muteLabel := "Mute"
	if st.status.Muted {
		muteLabel = "Unmute"
	}
	add("Sound", muteLabel, func() tea.Cmd { return m.setMuted(s, !st.status.Muted) }, "m")
	if !follower && s.Has(wiim.FeatureInput) {
		add("Sound", "Input…", func() tea.Cmd { return m.openInputs(s) }, "i")
	}
	if !follower && s.Has(wiim.FeatureEQ) {
		add("Sound", "EQ…", func() tea.Cmd { return m.openEQ(s) }, "e")
	}
	if s.Has(wiim.FeatureBalance) {
		add("Sound", "Balance…", func() tea.Cmd { return m.openBalance(s) }, "B")
	}

	// Grouping
	if s.Has(wiim.FeatureGroup) {
		if follower {
			add("Group", "Remove from "+leader.Name+"'s group", func() tea.Cmd { return m.confirmRemove(leader, s) }, "u")
		} else {
			if len(m.otherMains(s)) > 0 {
				add("Group", "Join another speaker's group…", func() tea.Cmd { return m.openJoin(s) }, "g")
			}
			if len(m.standaloneOthers(s)) > 0 {
				add("Group", "Add a speaker to this group…", func() tea.Cmd { return m.openAdd(s) }, "a")
			}
			if len(s.Followers) > 0 {
				add("Group", "Ungroup", func() tea.Cmd { return m.confirmUngroup(s) }, "u")
			}
		}
	}

	if s.Has(wiim.FeatureSleep) {
		add("Speaker", "Sleep timer…", func() tea.Cmd { return m.openSleep(s) }, "z")
	}
	if s.Has(wiim.FeatureRename) {
		add("Speaker", "Rename…", func() tea.Cmd { return m.openRename(s) }, "c")
	}
	if s.Has(wiim.FeatureLight) {
		add("Speaker", "Status light…", func() tea.Cmd { return m.openLight(s) })
	}
	if s.Has(wiim.FeatureReboot) {
		add("Speaker", "Restart speaker…", func() tea.Cmd { return m.confirmReboot(s) })
	}
	return out
}

// actionForKey maps a key to an action for the selected speaker.
func (m *model) actionForKey(s wiim.Speaker, key string) func() tea.Cmd {
	switch key {
	case "+", "=":
		return func() tea.Cmd { return m.changeVolume(s, volumeStep) }
	case "-", "_":
		return func() tea.Cmd { return m.changeVolume(s, -volumeStep) }
	case "]", "}":
		return func() tea.Cmd { return m.changeVolume(s, bigStep) }
	case "[", "{":
		return func() tea.Cmd { return m.changeVolume(s, -bigStep) }
	case " ":
		key = "space"
	}
	for _, a := range m.actions(s) {
		for _, k := range a.keys {
			if k == key {
				return a.run
			}
		}
	}
	return nil
}

func (m *model) openActions(s wiim.Speaker) {
	mn := &menu{title: s.Name}
	section := ""
	for _, a := range m.actions(s) {
		if a.section != section {
			section = a.section
			mn.items = append(mn.items, menuItem{label: section, header: true})
		}
		hint := ""
		if len(a.keys) > 0 {
			hint = a.keys[0]
		}
		mn.items = append(mn.items, menuItem{label: a.label, hint: hint, run: a.run})
	}
	mn.first()
	m.menu = mn
}

// ---- menu handling -----------------------------------------------------------

func (mn *menu) first() {
	for i, it := range mn.items {
		if !it.header {
			mn.cursor = i
			return
		}
	}
}

func (mn *menu) move(d int) {
	n := len(mn.items)
	for i := 1; i <= n; i++ {
		j := ((mn.cursor+d*i)%n + n) % n
		if !mn.items[j].header {
			mn.cursor = j
			return
		}
	}
}

func (m *model) menuKey(key string) (tea.Model, tea.Cmd) {
	mn := m.menu
	switch key {
	case "esc", "q", "left", "h":
		m.menu = nil
	case "up", "k", "shift+tab":
		mn.move(-1)
	case "down", "j", "tab":
		mn.move(1)
	case "enter", " ", "right", "l":
		it := mn.items[mn.cursor]
		m.menu = nil
		if it.run != nil {
			return m, it.run()
		}
	default:
		// Shortcut keys work inside the menu too.
		for _, it := range mn.items {
			if !it.header && it.hint == key && it.run != nil {
				m.menu = nil
				return m, it.run()
			}
		}
	}
	return m, nil
}

func (m *model) confirm(title, note, yes string, run func() tea.Cmd) tea.Cmd {
	m.menu = &menu{title: title, note: note, items: []menuItem{
		{label: yes, run: run},
		{label: "Cancel"},
	}}
	return nil
}

// ---- playback ----------------------------------------------------------------

func (m *model) togglePlay(leader wiim.Speaker) tea.Cmd {
	st := m.state(leader.Host)
	if st.status.Playing() {
		st.status.State = "pause"
	} else {
		st.status.State = "play"
	}
	return m.act(leader.Host, "", func(ctx context.Context) error { return m.c.TogglePlay(ctx, leader.Host) })
}

func (m *model) seek(leader wiim.Speaker, d time.Duration) tea.Cmd {
	st := m.state(leader.Host)
	pos := max(0, min(st.status.Duration-time.Second, st.status.Position+d))
	st.status.Position = pos
	return m.act(leader.Host, "", func(ctx context.Context) error { return m.c.Seek(ctx, leader.Host, pos) })
}

func nextRepeat(r string) string {
	switch r {
	case wiim.RepeatOff:
		return wiim.RepeatAll
	case wiim.RepeatAll:
		return wiim.RepeatOne
	}
	return wiim.RepeatOff
}

func (m *model) setPlayMode(leader wiim.Speaker, shuffle bool, repeat string) tea.Cmd {
	label := "Shuffle off"
	if shuffle {
		label = "Shuffle on"
	}
	label += " · repeat " + repeat
	return m.act(leader.Host, label, func(ctx context.Context) error {
		return m.c.SetPlayMode(ctx, leader.Host, shuffle, repeat)
	})
}

func (m *model) playPreset(leader wiim.Speaker, n int) tea.Cmd {
	return m.act(leader.Host, fmt.Sprintf("Playing preset %d", n), func(ctx context.Context) error {
		return m.c.PlayPreset(ctx, leader.Host, n)
	})
}

func (m *model) openPresets(leader wiim.Speaker) tea.Cmd {
	c := m.c
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		list, err := c.Presets(ctx, leader.Host)
		if err != nil {
			return menuMsg{err: fmt.Errorf("couldn't load presets: %w", err)}
		}
		if len(list) == 0 {
			return menuMsg{err: fmt.Errorf("no presets yet: add them in the WiiM Home app")}
		}
		mn := &menu{title: "Presets"}
		for _, p := range list {
			n := p.Number
			mn.items = append(mn.items, menuItem{
				label: fmt.Sprintf("%d  %s", p.Number, p.Name), hint: p.Source,
				run: func() tea.Cmd { return m.playPreset(leader, n) },
			})
		}
		return menuMsg{m: mn}
	}
}

// ---- sound ---------------------------------------------------------------------

func (m *model) openInputs(s wiim.Speaker) tea.Cmd {
	mn := &menu{title: "Input", note: "Not every model has every input."}
	for _, in := range wiim.Inputs {
		in := in
		mn.items = append(mn.items, menuItem{label: in.Name, run: func() tea.Cmd {
			return m.act(s.Host, "Switched to "+in.Name, func(ctx context.Context) error {
				return m.c.SwitchInput(ctx, s.Host, in.Mode)
			})
		}})
	}
	m.menu = mn
	return nil
}

func (m *model) openEQ(s wiim.Speaker) tea.Cmd {
	c := m.c
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		list, err := c.EQList(ctx, s.Host)
		if err != nil {
			return menuMsg{err: fmt.Errorf("couldn't load EQ presets: %w", err)}
		}
		mn := &menu{title: "EQ"}
		mn.items = append(mn.items, menuItem{label: "Off", run: func() tea.Cmd {
			return m.act(s.Host, "EQ off", func(ctx context.Context) error { return m.c.EQOff(ctx, s.Host) })
		}})
		for _, name := range list {
			name := name
			mn.items = append(mn.items, menuItem{label: name, run: func() tea.Cmd {
				return m.act(s.Host, "EQ: "+name, func(ctx context.Context) error { return m.c.EQLoad(ctx, s.Host, name) })
			}})
		}
		return menuMsg{m: mn}
	}
}

func (m *model) openBalance(s wiim.Speaker) tea.Cmd {
	cur := m.state(s.Host).balance
	mn := &menu{title: "Balance"}
	for _, b := range []struct {
		label string
		v     float64
	}{
		{"Left", -1}, {"More left", -0.6}, {"A little left", -0.3}, {"Centre", 0},
		{"A little right", 0.3}, {"More right", 0.6}, {"Right", 1},
	} {
		b := b
		item := menuItem{label: b.label, hint: balanceBar(b.v), run: func() tea.Cmd {
			return m.act(s.Host, "Balance: "+strings.ToLower(b.label), func(ctx context.Context) error {
				return m.c.SetBalance(ctx, s.Host, b.v)
			})
		}}
		mn.items = append(mn.items, item)
		if abs(b.v-cur) < 0.15 {
			mn.cursor = len(mn.items) - 1
		}
	}
	m.menu = mn
	return nil
}

// ---- groups ----------------------------------------------------------------------

// otherMains are main speakers s could join (not s, not its own group).
func (m *model) otherMains(s wiim.Speaker) []wiim.Speaker {
	var out []wiim.Speaker
	for _, x := range m.speakers {
		if !x.IsFollower() && x.Profile == s.Profile && x.Host != s.Host {
			out = append(out, x)
		}
	}
	return out
}

// standaloneOthers are speakers that could be added to s's group.
func (m *model) standaloneOthers(s wiim.Speaker) []wiim.Speaker {
	var out []wiim.Speaker
	for _, x := range m.speakers {
		if !x.IsFollower() && x.Profile == s.Profile && x.Host != s.Host && len(x.Followers) == 0 {
			out = append(out, x)
		}
	}
	return out
}

const stereoNote = "This splits the stereo pair. To pair them again, use the WiiM Home app."

func (m *model) openJoin(s wiim.Speaker) tea.Cmd {
	mn := &menu{title: "Join which group?", note: "Play what that speaker plays."}
	if s.Group.IsStereoPair() {
		mn.note = stereoNote
	} else if len(s.Followers) > 0 {
		mn.note = "Its own group is ungrouped first."
	}
	for _, target := range m.otherMains(s) {
		target := target
		mn.items = append(mn.items, menuItem{label: target.Name, hint: m.groupSummary(target), run: func() tea.Cmd {
			return m.actGroup(s.Host, s.Name+" joined "+target.Name, func(ctx context.Context) error {
				if len(s.Followers) > 0 {
					if err := m.c.Ungroup(ctx, s.Host); err != nil {
						return err
					}
				}
				return m.c.JoinGroup(ctx, s.Host, target.Host)
			})
		}})
	}
	m.menu = mn
	return nil
}

func (m *model) openAdd(s wiim.Speaker) tea.Cmd {
	mn := &menu{title: "Add which speaker to " + s.Name + "?", note: "It will play what " + s.Name + " plays."}
	if s.Group.IsStereoPair() {
		mn.note = "Adding a speaker to a stereo pair may not work on every model."
	}
	for _, x := range m.standaloneOthers(s) {
		x := x
		mn.items = append(mn.items, menuItem{label: x.Name, run: func() tea.Cmd {
			return m.actGroup(s.Host, x.Name+" joined "+s.Name, func(ctx context.Context) error {
				return m.c.JoinGroup(ctx, x.Host, s.Host)
			})
		}})
	}
	m.menu = mn
	return nil
}

func (m *model) confirmUngroup(s wiim.Speaker) tea.Cmd {
	note := "Every speaker in the group plays on its own again."
	if s.Group.IsStereoPair() {
		note = stereoNote
	}
	return m.confirm("Ungroup "+s.Name+"?", note, "Ungroup", func() tea.Cmd {
		return m.actGroup(s.Host, "Ungrouped "+s.Name, func(ctx context.Context) error { return m.c.Ungroup(ctx, s.Host) })
	})
}

func (m *model) confirmRemove(leader, f wiim.Speaker) tea.Cmd {
	note := f.Name + " will stop playing what " + leader.Name + " plays."
	if leader.Group.IsStereoPair() {
		note = stereoNote
	}
	return m.confirm("Remove "+f.Name+" from the group?", note, "Remove", func() tea.Cmd {
		return m.actGroup(leader.Host, "Removed "+f.Name, func(ctx context.Context) error {
			return m.c.RemoveFromGroup(ctx, leader.Host, f.Host)
		})
	})
}

func (m *model) groupSummary(s wiim.Speaker) string {
	switch {
	case s.Group.IsStereoPair():
		return "stereo pair"
	case len(s.Followers) > 0:
		return fmt.Sprintf("group of %d", len(s.Followers)+1)
	}
	return ""
}

// ---- speaker settings --------------------------------------------------------------

func (m *model) openSleep(s wiim.Speaker) tea.Cmd {
	title := "Sleep timer"
	if left := m.state(s.Host).sleep; left > 0 {
		title += " · " + shortDuration(left) + " left"
	}
	mn := &menu{title: title, note: "The speaker switches off when the timer ends."}
	for _, d := range []time.Duration{0, 15 * time.Minute, 30 * time.Minute, 45 * time.Minute, time.Hour, 90 * time.Minute, 2 * time.Hour} {
		d := d
		label, ok := "Off", "Sleep timer off"
		if d > 0 {
			label = shortDuration(d)
			ok = "Switching off in " + label
		}
		mn.items = append(mn.items, menuItem{label: label, run: func() tea.Cmd {
			return m.act(s.Host, ok, func(ctx context.Context) error { return m.c.SetSleepTimer(ctx, s.Host, d) })
		}})
	}
	m.menu = mn
	return nil
}

func (m *model) openRename(s wiim.Speaker) tea.Cmd {
	f := textinput.New()
	f.SetValue(s.Name)
	f.CharLimit = 40
	f.Width = 36
	f.Prompt = "› "
	f.CursorEnd()
	m.input = &prompt{title: "Rename " + s.Name, field: f, onSubmit: func(name string) tea.Cmd {
		if name == "" || name == s.Name {
			return nil
		}
		return m.actGroup(s.Host, "Renamed to "+name, func(ctx context.Context) error { return m.c.Rename(ctx, s.Host, name) })
	}}
	return m.input.field.Focus()
}

func (m *model) openLight(s wiim.Speaker) tea.Cmd {
	mn := &menu{title: "Status light"}
	for _, on := range []bool{true, false} {
		on := on
		label := "Off"
		if on {
			label = "On"
		}
		mn.items = append(mn.items, menuItem{label: label, run: func() tea.Cmd {
			return m.act(s.Host, "Status light "+strings.ToLower(label), func(ctx context.Context) error {
				return m.c.SetStatusLight(ctx, s.Host, on)
			})
		}})
	}
	m.menu = mn
	return nil
}

func (m *model) confirmReboot(s wiim.Speaker) tea.Cmd {
	return m.confirm("Restart "+s.Name+"?", "Playback stops for about a minute.", "Restart", func() tea.Cmd {
		return m.actGroup(s.Host, "Restarting "+s.Name, func(ctx context.Context) error { return m.c.Reboot(ctx, s.Host) })
	})
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
