package tui

import (
	"math/rand/v2"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The bars in the Player panel are decoration: the speaker never sends its
// audio to this computer, so they move while music plays and settle when it
// stops, but they don't follow the actual sound.

var barsEvery = 90 * time.Millisecond

var barTopSt = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#DB2777", Dark: "#F472B6"})

type barsAnim struct {
	level, target []float64 // 0…1 per bar
	running       bool      // a frame tick is scheduled
	frame         int
	rnd           *rand.Rand
}

type barsMsg struct{}

// playingNow reports whether the selected speaker's group is playing.
func (m *model) playingNow() bool {
	sel := m.selectedSpeaker()
	if sel == nil {
		return false
	}
	st := m.state(m.leaderOf(*sel).Host).status.State
	return st == "play" || st == "loading"
}

// ensureBars starts the animation when music plays. It stops by itself once
// the music stops and the bars have fallen, so an idle app uses no CPU.
func (m *model) ensureBars() tea.Cmd {
	if m.bars.running || !m.playingNow() {
		return nil
	}
	m.bars.running = true
	return barsTick()
}

func barsTick() tea.Cmd {
	return tea.Tick(barsEvery, func(time.Time) tea.Msg { return barsMsg{} })
}

// stepBars moves the bars one frame.
func (m *model) stepBars() tea.Cmd {
	b := &m.bars
	if b.rnd == nil {
		b.rnd = rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 1))
	}
	playing := m.playingNow()
	n := len(b.level)
	b.frame++
	kick := playing && b.frame%6 == 0 // a beat every ~half second
	moving := false
	for i := range n {
		pos := float64(i) / float64(max(1, n-1))
		loud := 0.95 - 0.45*pos // low notes on the left are louder
		switch {
		case !playing:
			b.target[i] = 0
		case kick && pos < 0.3:
			b.target[i] = loud * (0.85 + 0.15*b.rnd.Float64())
		case b.rnd.Float64() < 0.3:
			b.target[i] = loud * (0.2 + 0.8*b.rnd.Float64())
		}
		if b.target[i] > b.level[i] {
			b.level[i] += (b.target[i] - b.level[i]) * 0.6
		} else {
			b.level[i] = max(b.target[i], b.level[i]-0.07)
		}
		if b.level[i] > 0.001 {
			moving = true
		}
	}
	if !playing && !moving {
		b.running = false
		return nil
	}
	return barsTick()
}

// barsView draws the bars w cells wide and rows tall.
func (m *model) barsView(w, rows int) string {
	n := max(1, (w+1)/3) // two cells per bar, one apart
	b := &m.bars
	if len(b.level) != n {
		level := make([]float64, n)
		copy(level, b.level)
		b.level, b.target = level, make([]float64, n)
	}
	blocks := []rune(" ▁▂▃▄▅▆▇█")
	lines := make([]string, rows)
	for r := range rows {
		floor := (rows - 1 - r) * 8 // eighths below this row
		var sb strings.Builder
		for i, lv := range b.level {
			if i > 0 {
				sb.WriteByte(' ')
			}
			v := int(lv*float64(rows*8) + 0.5)
			cell := max(0, min(8, v-floor))
			switch {
			case v == 0 && r == rows-1:
				sb.WriteString(barBackSt.Render("▁▁"))
			case r == 0 && rows > 1:
				sb.WriteString(barTopSt.Render(strings.Repeat(string(blocks[cell]), 2)))
			default:
				sb.WriteString(barFillSt.Render(strings.Repeat(string(blocks[cell]), 2)))
			}
		}
		lines[r] = pad(sb.String(), w)
	}
	return strings.Join(lines, "\n")
}
