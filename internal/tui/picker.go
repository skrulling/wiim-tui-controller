package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/skrulling/wiim-tui-controller/internal/wiim"
)

// picker is a small pop-up list (inputs, EQ presets, saved presets).
type picker struct {
	title  string
	items  []pickItem
	cursor int
	apply  func(item pickItem) tea.Cmd
}

type pickItem struct {
	label  string
	detail string
	value  string
}

func (m *model) pickerKey(key string) (tea.Model, tea.Cmd) {
	p := m.picker
	switch key {
	case "esc", "q":
		m.picker = nil
	case "up", "k":
		p.cursor = (p.cursor - 1 + len(p.items)) % len(p.items)
	case "down", "j", "tab":
		p.cursor = (p.cursor + 1) % len(p.items)
	case "enter", " ", "space":
		item := p.items[p.cursor]
		m.picker = nil
		return m, p.apply(item)
	default:
		// Jump to the first item starting with the typed letter.
		if len(key) == 1 {
			for i, it := range p.items {
				if strings.HasPrefix(strings.ToLower(it.label), strings.ToLower(key)) {
					p.cursor = i
					break
				}
			}
		}
	}
	return m, nil
}

func (m *model) openInputPicker(s *wiim.Speaker) tea.Cmd {
	host := s.Host
	p := &picker{title: "Input"}
	for _, in := range wiim.Inputs {
		p.items = append(p.items, pickItem{label: in.Name, value: in.Mode})
	}
	p.apply = func(it pickItem) tea.Cmd {
		return m.act(host, "Switched to "+it.label, func(ctx context.Context) error {
			return m.c.SwitchInput(ctx, host, it.value)
		})
	}
	m.picker = p
	return nil
}

func (m *model) openEQPicker(s *wiim.Speaker) tea.Cmd {
	host, c := s.Host, m.c
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		list, err := c.EQList(ctx, host)
		if err != nil {
			return pickerMsg{err: fmt.Errorf("couldn't load EQ presets: %w", err)}
		}
		p := &picker{title: "EQ"}
		p.items = append(p.items, pickItem{label: "Off", value: ""})
		for _, name := range list {
			p.items = append(p.items, pickItem{label: name, value: name})
		}
		p.apply = func(it pickItem) tea.Cmd {
			if it.value == "" {
				return m.act(host, "EQ off", func(ctx context.Context) error { return m.c.EQOff(ctx, host) })
			}
			return m.act(host, "EQ: "+it.label, func(ctx context.Context) error { return m.c.EQLoad(ctx, host, it.value) })
		}
		return pickerMsg{p: p}
	}
}

func (m *model) openPresetPicker(s *wiim.Speaker) tea.Cmd {
	host, c := s.Host, m.c
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		list, err := c.Presets(ctx, host)
		if err != nil {
			return pickerMsg{err: fmt.Errorf("couldn't load presets: %w", err)}
		}
		if len(list) == 0 {
			return pickerMsg{err: fmt.Errorf("no presets yet; add them in the WiiM Home app")}
		}
		p := &picker{title: "Presets"}
		for _, pr := range list {
			p.items = append(p.items, pickItem{
				label:  fmt.Sprintf("%d  %s", pr.Number, pr.Name),
				detail: pr.Source,
				value:  fmt.Sprint(pr.Number),
			})
		}
		p.apply = func(it pickItem) tea.Cmd {
			var n int
			fmt.Sscan(it.value, &n)
			return m.act(host, "Playing preset "+it.value, func(ctx context.Context) error { return m.c.PlayPreset(ctx, host, n) })
		}
		return pickerMsg{p: p}
	}
}
