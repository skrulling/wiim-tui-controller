package tui

import (
	"context"
	"fmt"
	"image"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/skrulling/wiim-tui-controller/internal/wiim"
)

// Album art is drawn with half-block characters: each cell is two pixels,
// the top one as the text colour of "▀" and the bottom one as the background.
// That works in any terminal with colour, without image protocols.

type artCache struct {
	images  map[string]image.Image // by URL
	failed  map[string]time.Time   // URL -> when its download failed
	pending string                 // URL being downloaded

	// The last drawing, since the image doesn't change between frames.
	drawnURL       string
	drawnW, drawnH int
	drawn          string
}

// artRetry is how long to wait before trying a failed cover again.
var artRetry = 30 * time.Second

type artMsg struct {
	url string
	img image.Image
}

// artURL is the cover of what the selected speaker is playing, if any.
func (m *model) artURL() string {
	sel := m.selectedSpeaker()
	if sel == nil {
		return ""
	}
	lst := m.state(m.leaderOf(*sel).Host)
	if lst.status.State == "stop" || !wiim.IsWebURL(lst.meta.ArtURL) {
		return ""
	}
	return lst.meta.ArtURL
}

// ensureArt starts downloading the current cover if it isn't loaded yet.
func (m *model) ensureArt() tea.Cmd {
	url := m.artURL()
	if url == "" || url == m.art.pending {
		return nil
	}
	if _, ok := m.art.images[url]; ok {
		return nil
	}
	if t, ok := m.art.failed[url]; ok && time.Since(t) < artRetry {
		return nil
	}
	m.art.pending = url
	c := m.c
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		img, _ := c.AlbumArt(ctx, url)
		return artMsg{url: url, img: img}
	}
}

func (m *model) gotArt(msg artMsg) {
	if m.art.images == nil || len(m.art.images) > 20 {
		m.art.images = map[string]image.Image{}
	}
	if m.art.failed == nil || len(m.art.failed) > 20 {
		m.art.failed = map[string]time.Time{}
	}
	if msg.img != nil {
		m.art.images[msg.url] = msg.img
		delete(m.art.failed, msg.url)
	} else {
		m.art.failed[msg.url] = time.Now() // try again after artRetry
	}
	if m.art.pending == msg.url {
		m.art.pending = ""
	}
}

// artView is the cover, w cells wide and h tall, or a placeholder.
func (m *model) artView(w, h int) string {
	url := m.artURL()
	img := m.art.images[url]
	if img == nil {
		return artPlaceholder(w, h)
	}
	if m.art.drawnURL != url || m.art.drawnW != w || m.art.drawnH != h {
		m.art.drawn = renderArt(img, w, h)
		m.art.drawnURL, m.art.drawnW, m.art.drawnH = url, w, h
	}
	return m.art.drawn
}

func renderArt(img image.Image, w, h int) string {
	b := img.Bounds()
	pw, ph := w, h*2
	// pixel averages the block of source pixels behind one output pixel.
	pixel := func(x, y int) string {
		x0, x1 := b.Min.X+x*b.Dx()/pw, b.Min.X+(x+1)*b.Dx()/pw
		y0, y1 := b.Min.Y+y*b.Dy()/ph, b.Min.Y+(y+1)*b.Dy()/ph
		x1, y1 = max(x1, x0+1), max(y1, y0+1)
		step := max(1, (x1-x0)/6) // a sample grid is plenty for a few cells
		var r, g, bl, n uint32
		for yy := y0; yy < y1; yy += step {
			for xx := x0; xx < x1; xx += step {
				cr, cg, cb, _ := img.At(xx, yy).RGBA()
				r, g, bl, n = r+cr>>8, g+cg>>8, bl+cb>>8, n+1
			}
		}
		return fmt.Sprintf("#%02x%02x%02x", r/n, g/n, bl/n)
	}
	lines := make([]string, h)
	for row := range h {
		var sb strings.Builder
		for col := range w {
			st := lipgloss.NewStyle().
				Foreground(lipgloss.Color(pixel(col, row*2))).
				Background(lipgloss.Color(pixel(col, row*2+1)))
			sb.WriteString(st.Render("▀"))
		}
		lines[row] = sb.String()
	}
	return strings.Join(lines, "\n")
}

// artPlaceholder is a faint frame with a note in the middle.
func artPlaceholder(w, h int) string {
	if w < 3 || h < 3 {
		return strings.TrimSuffix(strings.Repeat(strings.Repeat(" ", w)+"\n", h), "\n")
	}
	lines := make([]string, h)
	lines[0] = borderSt.Render("╭" + strings.Repeat("─", w-2) + "╮")
	for i := 1; i < h-1; i++ {
		mid := strings.Repeat(" ", w-2)
		if i == h/2 {
			mid = strings.Repeat(" ", (w-3)/2) + subtleSt.Render("♪") + strings.Repeat(" ", w-3-(w-3)/2)
		}
		lines[i] = borderSt.Render("│") + mid + borderSt.Render("│")
	}
	lines[h-1] = borderSt.Render("╰" + strings.Repeat("─", w-2) + "╯")
	return strings.Join(lines, "\n")
}
