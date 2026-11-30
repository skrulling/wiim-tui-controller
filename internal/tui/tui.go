// Package tui is the interactive WiiM controller (Bubble Tea).
package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/skrulling/wiim-tui-controller/internal/wiim"
)

type Options struct {
	Hosts   []string      // fixed addresses; skips the network scan
	Speaker string        // initially selected speaker (part of its name)
	Scan    time.Duration // network scan time
	Version string
}

func Run(c *wiim.Client, o Options) error {
	m := newModel(c, o)
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

const (
	refreshEvery = 2 * time.Second
	volumeStep   = 2
	bigStep      = 5
)

type speakerState struct {
	status     wiim.Status
	meta       wiim.MetaInfo
	err        error
	loaded     bool
	lastLocal  time.Time // last volume/mute change made here
	sendingVol bool
	sentVol    int
	wantVol    int
}

type model struct {
	c    *wiim.Client
	opts Options

	speakers []wiim.Speaker
	states   map[string]*speakerState // by host
	selected string                   // host of the selected main speaker
	scanning bool

	picker   *picker
	showHelp bool

	message      string
	messageIsErr bool
	messageUntil time.Time

	width, height int
}

func newModel(c *wiim.Client, o Options) *model {
	return &model{c: c, opts: o, states: map[string]*speakerState{}, scanning: true}
}

// ---- messages -------------------------------------------------------------

type discoveredMsg struct {
	speakers []wiim.Speaker
	full     bool // from a network scan (vs. cached/fixed addresses)
	err      error
}

type statusMsg struct {
	host   string
	status wiim.Status
	meta   wiim.MetaInfo
	err    error
}

type tickMsg time.Time

type volSentMsg struct {
	host string
	vol  int
	err  error
}

type doneMsg struct {
	host string // refresh this speaker afterwards
	msg  string // confirmation to show
	err  error
}

type pickerMsg struct {
	p   *picker
	err error
}

// ---- commands -------------------------------------------------------------

func (m *model) discover(hosts []string, scan time.Duration, full bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), scan+6*time.Second)
		defer cancel()
		sp, err := wiim.Discover(ctx, m.c, scan, hosts)
		if full && err == nil {
			wiim.SaveCachedHosts(sp)
		}
		return discoveredMsg{speakers: sp, full: full, err: err}
	}
}

func (m *model) fetchStatus(s wiim.Speaker) tea.Cmd {
	c := m.c
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		st, err := c.Status(ctx, s.Host)
		msg := statusMsg{host: s.Host, status: st, err: err}
		if err == nil && !s.IsFollower() && st.State != "stop" {
			if meta, err := c.MetaInfo(ctx, s.Host); err == nil {
				msg.meta = meta
			}
		}
		if msg.meta.Title == "" {
			msg.meta = wiim.MetaInfo{Title: st.Title, Artist: st.Artist, Album: st.Album}
		}
		return msg
	}
}

func (m *model) refreshAll() tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(m.speakers))
	for _, s := range m.speakers {
		cmds = append(cmds, m.fetchStatus(s))
	}
	return tea.Batch(cmds...)
}

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// act runs a control command in the background and reports back.
func (m *model) act(host, ok string, f func(ctx context.Context) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := f(ctx)
		return doneMsg{host: host, msg: ok, err: err}
	}
}

func (m *model) sendVolume(host string, v int) tea.Cmd {
	c := m.c
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		return volSentMsg{host: host, vol: v, err: c.SetVolume(ctx, host, v)}
	}
}

// ---- Bubble Tea -------------------------------------------------------------

func (m *model) Init() tea.Cmd {
	if len(m.opts.Hosts) > 0 {
		return tea.Batch(m.discover(m.opts.Hosts, 0, false), tick())
	}
	cmds := []tea.Cmd{m.discover(nil, m.opts.Scan, true), tick()}
	if cached := wiim.LoadCachedHosts(); len(cached) > 0 {
		cmds = append(cmds, m.discover(cached, 0, false))
	}
	return tea.Batch(cmds...)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case discoveredMsg:
		if msg.full || len(m.opts.Hosts) > 0 {
			m.scanning = false
		}
		if msg.err != nil && len(m.speakers) == 0 {
			m.flash("Network scan failed: "+msg.err.Error(), true)
			return m, nil
		}
		m.mergeSpeakers(msg.speakers, msg.full)
		return m, m.refreshAll()

	case statusMsg:
		st := m.state(msg.host)
		st.err = msg.err
		if msg.err == nil {
			// Don't let a refresh undo a change the user is making right now.
			recent := time.Since(st.lastLocal) < 1500*time.Millisecond || st.sendingVol
			vol, muted := st.status.Volume, st.status.Muted
			st.status = msg.status
			if recent && st.loaded {
				st.status.Volume, st.status.Muted = vol, muted
			}
			st.meta = msg.meta
			st.loaded = true
		}
		return m, nil

	case tickMsg:
		if m.messageUntil.Before(time.Now()) {
			m.message = ""
		}
		return m, tea.Batch(m.refreshAll(), tick())

	case volSentMsg:
		st := m.state(msg.host)
		st.sendingVol = false
		if msg.err != nil {
			m.flash("Couldn't set volume: "+msg.err.Error(), true)
			return m, nil
		}
		st.sentVol = msg.vol
		if st.wantVol != msg.vol {
			st.sendingVol = true
			return m, m.sendVolume(msg.host, st.wantVol)
		}
		return m, nil

	case doneMsg:
		if msg.err != nil {
			m.flash(msg.err.Error(), true)
		} else if msg.msg != "" {
			m.flash(msg.msg, false)
		}
		if s := m.speakerByHost(msg.host); s != nil {
			return m, m.fetchStatus(*s)
		}
		return m, nil

	case pickerMsg:
		if msg.err != nil {
			m.flash(msg.err.Error(), true)
			return m, nil
		}
		m.picker = msg.p
		return m, nil
	}
	return m, nil
}

func (m *model) mergeSpeakers(found []wiim.Speaker, full bool) {
	byHost := map[string]wiim.Speaker{}
	if !full {
		for _, s := range m.speakers {
			byHost[s.Host] = s
		}
	}
	for _, s := range found {
		byHost[s.Host] = s
	}
	// A full scan replaces the list, but keep speakers it missed that still
	// answer (mDNS can be patchy) — they drop out if they stop answering.
	if full {
		for _, s := range m.speakers {
			if _, ok := byHost[s.Host]; !ok {
				if st := m.states[s.Host]; st != nil && st.err == nil && st.loaded {
					byHost[s.Host] = s
				}
			}
		}
	}
	list := make([]wiim.Speaker, 0, len(byHost))
	for _, s := range byHost {
		list = append(list, s)
	}
	wiim.Sort(list)
	m.speakers = list

	if m.selectedSpeaker() == nil {
		m.selected = ""
		if m.opts.Speaker != "" {
			want := strings.ToLower(m.opts.Speaker)
			for _, s := range list {
				if strings.Contains(strings.ToLower(s.Name), want) {
					m.selected = m.leaderOf(s).Host
					break
				}
			}
		}
		if m.selected == "" {
			for _, s := range list {
				if !s.IsFollower() {
					m.selected = s.Host
					break
				}
			}
		}
	}
}

// ---- key handling -----------------------------------------------------------

func (m *model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()

	if key == "ctrl+c" {
		return m, tea.Quit
	}
	if m.picker != nil {
		return m.pickerKey(key)
	}
	if m.showHelp {
		m.showHelp = false
		if key != "q" {
			return m, nil
		}
	}

	s := m.selectedSpeaker()

	switch key {
	case "q":
		return m, tea.Quit
	case "?":
		m.showHelp = true
		return m, nil
	case "up", "k":
		m.moveSelection(-1)
		return m, nil
	case "down", "j", "tab":
		m.moveSelection(1)
		return m, nil
	case "r":
		m.scanning = true
		m.flash("Scanning the network…", false)
		return m, m.discover(m.opts.Hosts, m.opts.Scan, len(m.opts.Hosts) == 0)
	}

	if s == nil {
		return m, nil
	}
	sp := *s // copy: the speaker list may be replaced while a command runs
	s = &sp

	switch key {
	case "right", "l", "+", "=":
		return m, m.changeVolume(s, volumeStep)
	case "left", "h", "-", "_":
		return m, m.changeVolume(s, -volumeStep)
	case "shift+right", "L", "]":
		return m, m.changeVolume(s, bigStep)
	case "shift+left", "H", "[":
		return m, m.changeVolume(s, -bigStep)
	case "m":
		st := m.state(s.Host)
		muted := !st.status.Muted
		st.status.Muted = muted
		st.lastLocal = time.Now()
		label := "Unmuted"
		if muted {
			label = "Muted"
		}
		return m, m.act(s.Host, label, func(ctx context.Context) error { return m.c.SetMute(ctx, s.Host, muted) })
	case " ", "space", "enter":
		st := m.state(s.Host)
		if st.status.Playing() {
			st.status.State = "pause"
		} else {
			st.status.State = "play"
		}
		return m, m.act(s.Host, "", func(ctx context.Context) error { return m.c.TogglePlay(ctx, s.Host) })
	case "n", ">", ".":
		return m, m.act(s.Host, "Next track", func(ctx context.Context) error { return m.c.Next(ctx, s.Host) })
	case "b", "<", ",":
		return m, m.act(s.Host, "Previous track", func(ctx context.Context) error { return m.c.Prev(ctx, s.Host) })
	case "i":
		return m, m.openInputPicker(s)
	case "e":
		return m, m.openEQPicker(s)
	case "p":
		return m, m.openPresetPicker(s)
	}
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		n := int(key[0] - '0')
		return m, m.act(s.Host, fmt.Sprintf("Playing preset %d", n), func(ctx context.Context) error { return m.c.PlayPreset(ctx, s.Host, n) })
	}
	return m, nil
}

func (m *model) changeVolume(s *wiim.Speaker, delta int) tea.Cmd {
	st := m.state(s.Host)
	if !st.loaded {
		return nil
	}
	v := max(0, min(100, st.status.Volume+delta))
	st.status.Volume = v
	st.lastLocal = time.Now()
	st.wantVol = v
	var cmds []tea.Cmd
	if st.status.Muted && delta > 0 {
		st.status.Muted = false
		cmds = append(cmds, m.act(s.Host, "", func(ctx context.Context) error { return m.c.SetMute(ctx, s.Host, false) }))
	}
	// Only one request at a time; when it's back, the newest level is sent.
	if !st.sendingVol {
		st.sendingVol = true
		cmds = append(cmds, m.sendVolume(s.Host, v))
	}
	return tea.Batch(cmds...)
}

func (m *model) moveSelection(d int) {
	mains := m.mainSpeakers()
	if len(mains) == 0 {
		return
	}
	i := 0
	for j, s := range mains {
		if s.Host == m.selected {
			i = j
		}
	}
	i = (i + d + len(mains)) % len(mains)
	m.selected = mains[i].Host
}

// ---- helpers ----------------------------------------------------------------

func (m *model) state(host string) *speakerState {
	st := m.states[host]
	if st == nil {
		st = &speakerState{}
		m.states[host] = st
	}
	return st
}

func (m *model) speakerByHost(host string) *wiim.Speaker {
	for i := range m.speakers {
		if m.speakers[i].Host == host {
			return &m.speakers[i]
		}
	}
	return nil
}

func (m *model) selectedSpeaker() *wiim.Speaker { return m.speakerByHost(m.selected) }

func (m *model) mainSpeakers() []wiim.Speaker {
	var out []wiim.Speaker
	for _, s := range m.speakers {
		if !s.IsFollower() {
			out = append(out, s)
		}
	}
	return out
}

func (m *model) leaderOf(s wiim.Speaker) wiim.Speaker {
	if !s.IsFollower() {
		return s
	}
	for _, l := range m.speakers {
		for _, f := range l.Followers {
			if f.UUID == s.Info.UUID {
				return l
			}
		}
	}
	return s
}

func (m *model) followersOf(s wiim.Speaker) []wiim.Speaker {
	var out []wiim.Speaker
	for _, f := range s.Followers {
		for _, x := range m.speakers {
			if x.Info.UUID == f.UUID {
				out = append(out, x)
			}
		}
	}
	return out
}

func (m *model) flash(text string, isErr bool) {
	m.message = text
	m.messageIsErr = isErr
	m.messageUntil = time.Now().Add(4 * time.Second)
}
