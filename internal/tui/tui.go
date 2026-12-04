// Package tui is the interactive WiiM controller (Bubble Tea).
package tui

import (
	"context"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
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
	_, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
	return err
}

// Timings are variables so tests can speed them up.
var (
	refreshEvery = 2 * time.Second
	groupSettle  = 3 * time.Second // speakers take a moment to regroup
)

const (
	extrasEvery = 10 * time.Second
	volumeStep  = 2
	bigStep     = 5
	seekStep    = 10 * time.Second
)

type speakerState struct {
	status     wiim.Status
	meta       wiim.MetaInfo
	err        error
	loaded     bool
	lastLocal  time.Time // last volume/mute change made here
	sendingVol bool
	wantVol    int

	// Slower-changing details, fetched for the selected speaker.
	sleep         time.Duration
	balance       float64
	extrasLoaded  bool
	extrasFetched time.Time
}

type model struct {
	c    *wiim.Client
	opts Options

	speakers []wiim.Speaker
	states   map[string]*speakerState // by host
	selected string                   // host of the selected row (main or follower)
	scanning bool

	// At most one of these pop-ups is open.
	menu  *menu
	input *prompt

	message      string
	messageIsErr bool
	messageUntil time.Time

	focus         int // focused panel (panelSpeakers, …)
	settingCursor int // selected row in the Settings panel

	width, height int
	panelRects    [panelCount]rect // where each panel was drawn (for the mouse)
	footerY       int              // screen row of the key bar
	footerHits    []footerHit      // clickable key hints in it

	art  artCache
	bars barsAnim
}

// footerHit is a clickable key hint in the bottom bar (btop-style).
type footerHit struct {
	x0, x1 int
	press  string // key to press when clicked
}

// keyMsg turns a key name back into a key press (for clickable hints).
func keyMsg(k string) tea.KeyMsg {
	switch k {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "space":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

type prompt struct {
	title    string
	field    textinput.Model
	onSubmit func(string) tea.Cmd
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

type extrasMsg struct {
	host    string
	sleep   time.Duration
	balance float64
}

type tickMsg time.Time

type rescanMsg struct{}

type volSentMsg struct {
	host string
	vol  int
	err  error
}

type doneMsg struct {
	host   string // refresh this speaker afterwards
	msg    string // confirmation to show
	err    error
	rescan bool // groups changed: look again after the speakers settle
}

type menuMsg struct {
	m   *menu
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

// rediscover refreshes known speakers (and scans, unless addresses are fixed).
func (m *model) rediscover() tea.Cmd {
	if len(m.opts.Hosts) > 0 {
		return m.discover(m.opts.Hosts, 0, false)
	}
	return m.discover(nil, m.opts.Scan, true)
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

func (m *model) fetchExtras(s wiim.Speaker) tea.Cmd {
	c, host := m.c, s.Host
	m.state(host).extrasFetched = time.Now()
	sleepOK, balOK := s.Has(wiim.FeatureSleep), s.Has(wiim.FeatureBalance)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		msg := extrasMsg{host: host}
		if sleepOK {
			msg.sleep, _ = c.SleepTimer(ctx, host)
		}
		if balOK {
			msg.balance, _ = c.Balance(ctx, host)
		}
		return msg
	}
}

func (m *model) refreshAll() tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(m.speakers)+1)
	for _, s := range m.speakers {
		cmds = append(cmds, m.fetchStatus(s))
	}
	if s := m.selectedSpeaker(); s != nil && !s.IsBasic() && time.Since(m.state(s.Host).extrasFetched) > extrasEvery {
		cmds = append(cmds, m.fetchExtras(*s))
	}
	return tea.Batch(cmds...)
}

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// act runs a control command in the background and reports back.
func (m *model) act(host, ok string, f func(ctx context.Context) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		return doneMsg{host: host, msg: ok, err: f(ctx)}
	}
}

// actGroup is act for grouping changes, which need a re-scan afterwards.
func (m *model) actGroup(host, ok string, f func(ctx context.Context) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		return doneMsg{host: host, msg: ok, err: f(ctx), rescan: true}
	}
}

func (m *model) sendVolume(host string, v int) tea.Cmd {
	c := m.c
	s := m.speakerByHost(host)
	leader := ""
	if s != nil && s.IsFollower() {
		leader = m.leaderOf(*s).Host
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		var err error
		if leader != "" && leader != host {
			err = c.SetFollowerVolume(ctx, leader, host, v)
		} else {
			err = c.SetVolume(ctx, host, v)
		}
		return volSentMsg{host: host, vol: v, err: err}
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

// Update handles a message, then starts loading album art or animating the
// bars if the player now needs it.
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := m.update(msg)
	return m, tea.Batch(cmd, m.ensureArt(), m.ensureBars())
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case artMsg:
		m.gotArt(msg)
		return m, nil

	case barsMsg:
		return m, m.stepBars()

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)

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

	case rescanMsg:
		m.scanning = true
		return m, m.rediscover()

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

	case extrasMsg:
		st := m.state(msg.host)
		st.sleep, st.balance, st.extrasLoaded = msg.sleep, msg.balance, true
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
		var cmds []tea.Cmd
		if s := m.speakerByHost(msg.host); s != nil {
			cmds = append(cmds, m.fetchStatus(*s), m.fetchExtras(*s))
		}
		if msg.rescan && msg.err == nil {
			// Speakers take a few seconds to regroup.
			cmds = append(cmds, tea.Tick(groupSettle, func(time.Time) tea.Msg { return rescanMsg{} }))
		}
		return m, tea.Batch(cmds...)

	case menuMsg:
		if msg.err != nil {
			m.flash(msg.err.Error(), true)
			return m, nil
		}
		m.menu = msg.m
		return m, nil
	}

	if m.input != nil {
		var cmd tea.Cmd
		m.input.field, cmd = m.input.field.Update(msg)
		return m, cmd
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
					m.selected = s.Host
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

// ---- keys -----------------------------------------------------------------------

func (m *model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()

	if key == "ctrl+c" {
		return m, tea.Quit
	}
	if m.input != nil {
		switch key {
		case "esc":
			m.input = nil
			return m, nil
		case "enter":
			in := m.input
			m.input = nil
			return m, in.onSubmit(strings.TrimSpace(in.field.Value()))
		}
		var cmd tea.Cmd
		m.input.field, cmd = m.input.field.Update(k)
		return m, cmd
	}
	if m.menu != nil {
		return m.menuKey(key)
	}

	switch key {
	case "q":
		return m, tea.Quit
	case "?":
		m.openKeysMenu()
		return m, nil
	case "esc":
		m.focus = panelSpeakers
		return m, nil
	case "1", "2", "3":
		m.focus = int(key[0] - '1')
		return m, nil
	case "tab", "right", "l":
		m.focusPanel(1)
		return m, nil
	case "shift+tab", "left", "h":
		m.focusPanel(-1)
		return m, nil
	case "r":
		m.scanning = true
		m.flash("Scanning the network…", false)
		return m, m.rediscover()
	}

	s := m.selectedSpeaker()
	if s == nil {
		return m, nil
	}
	sp := *s // copy: the speaker list may be replaced while a command runs
	if cmd, ok := m.panelKey(sp, key); ok {
		return m, cmd
	}
	if a := m.actionForKey(sp, key); a != nil {
		return m, a()
	}
	return m, nil
}

func (m *model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.menu != nil || m.input != nil {
		return m, nil
	}
	if msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress && msg.Y == m.footerY {
		for _, h := range m.footerHits {
			if msg.X >= h.x0 && msg.X < h.x1 {
				return m.handleKey(keyMsg(h.press))
			}
		}
		return m, nil
	}
	s := m.selectedSpeaker()
	switch {
	case msg.Button == tea.MouseButtonWheelUp && msg.Action == tea.MouseActionPress && s != nil:
		return m, m.changeVolume(*s, volumeStep)
	case msg.Button == tea.MouseButtonWheelDown && msg.Action == tea.MouseActionPress && s != nil:
		return m, m.changeVolume(*s, -volumeStep)
	case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
		for p, r := range m.panelRects {
			if !r.contains(msg.X, msg.Y) {
				continue
			}
			m.focus = p
			row := msg.Y - r.y - 1 // inside the top border
			switch p {
			case panelSpeakers:
				if rows := m.rows(); row >= 0 && row < len(rows) {
					m.selected = rows[row].Host
					return m, m.extrasForSelection()
				}
			case panelSettings:
				if s != nil && row >= 0 && row < len(m.settings(*s)) {
					m.settingCursor = row
				}
			}
			return m, nil
		}
	}
	return m, nil
}

func (m *model) extrasForSelection() tea.Cmd {
	s := m.selectedSpeaker()
	if s == nil || time.Since(m.state(s.Host).extrasFetched) < extrasEvery {
		return nil
	}
	return m.fetchExtras(*s)
}

func (m *model) changeVolume(s wiim.Speaker, delta int) tea.Cmd {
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
		cmds = append(cmds, m.setMuted(s, false))
	}
	// Only one request at a time; when it's back, the newest level is sent.
	if !st.sendingVol {
		st.sendingVol = true
		cmds = append(cmds, m.sendVolume(s.Host, v))
	}
	return tea.Batch(cmds...)
}

func (m *model) setMuted(s wiim.Speaker, muted bool) tea.Cmd {
	st := m.state(s.Host)
	st.status.Muted = muted
	st.lastLocal = time.Now()
	label := "Unmuted " + s.Name
	if muted {
		label = "Muted " + s.Name
	}
	if s.IsFollower() {
		leader := m.leaderOf(s).Host
		return m.act(s.Host, label, func(ctx context.Context) error {
			return m.c.SetFollowerMute(ctx, leader, s.Host, muted)
		})
	}
	return m.act(s.Host, label, func(ctx context.Context) error { return m.c.SetMute(ctx, s.Host, muted) })
}

// rows are the speaker list in display order: each main speaker followed by
// its followers.
func (m *model) rows() []wiim.Speaker {
	var out []wiim.Speaker
	for _, s := range m.speakers {
		if s.IsFollower() {
			continue
		}
		out = append(out, s)
		out = append(out, m.followersOf(s)...)
	}
	// Followers whose main speaker wasn't found still need a row.
	for _, s := range m.speakers {
		if s.IsFollower() && m.leaderOf(s).Host == s.Host {
			out = append(out, s)
		}
	}
	return out
}

func (m *model) moveSelection(d int) {
	rows := m.rows()
	if len(rows) == 0 {
		return
	}
	i := 0
	for j, s := range rows {
		if s.Host == m.selected {
			i = j
		}
	}
	i = (i + d + len(rows)) % len(rows)
	m.selected = rows[i].Host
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
