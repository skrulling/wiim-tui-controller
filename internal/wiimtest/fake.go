// Package wiimtest runs fake WiiM speakers for tests: HTTPS servers that
// answer the API like real speakers, including grouping.
package wiimtest

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Cluster is a set of fake speakers that can group with each other.
type Cluster struct {
	mu       sync.Mutex
	speakers []*Speaker
	Log      []string // "host command" for every request
}

type Speaker struct {
	Name     string
	UUID     string
	Host     string // ip:port of its server
	Volume   int
	Muted    bool
	State    string
	Leader   *Speaker   // set when following another speaker
	Members  []*Speaker // followers, when leading
	Stereo   bool       // group is a stereo pair
	Shutdown int
	Balance  float64
	Loop     int
	Basic    bool          // UPnP only (see AddBasic)
	MkII     bool          // certificate API plus UPnP (see AddMkII)
	UPnPAddr string        // MkII: where its UPnP renderer is
	Position time.Duration // basic speakers
}

// New starts one fake speaker per name.
func New(t *testing.T, names ...string) *Cluster {
	c := &Cluster{}
	for i, name := range names {
		s := &Speaker{Name: name, UUID: fmt.Sprintf("FF00000000000000000000%02X", i), Volume: 20, State: "stop", Loop: 4}
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/art.png" {
				serveArt(w)
				return
			}
			c.handle(s, w, r.URL.Query().Get("command"))
		}))
		t.Cleanup(srv.Close)
		s.Host = strings.TrimPrefix(srv.URL, "https://")
		c.speakers = append(c.speakers, s)
	}
	return c
}

func (c *Cluster) Hosts() []string {
	var out []string
	for _, s := range c.speakers {
		out = append(out, s.Host)
	}
	return out
}

func (c *Cluster) Get(name string) *Speaker {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.speakers {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// Pair makes follower a stereo-paired follower of leader (as the WiiM Home app would).
func (c *Cluster) Pair(leader, follower string) {
	l, f := c.Get(leader), c.Get(follower)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.join(f, l)
	l.Stereo = true
}

// Join makes follower follow leader.
func (c *Cluster) Join(follower, leader string) {
	f, l := c.Get(follower), c.Get(leader)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.join(f, l)
}

func (c *Cluster) byHost(h string) *Speaker {
	for _, s := range c.speakers {
		if s.Host == h {
			return s
		}
	}
	return nil
}

func (c *Cluster) join(f, l *Speaker) {
	c.leave(f)
	f.Leader = l
	l.Members = append(l.Members, f)
}

func (c *Cluster) leave(f *Speaker) {
	if l := f.Leader; l != nil {
		for i, m := range l.Members {
			if m == f {
				l.Members = append(l.Members[:i], l.Members[i+1:]...)
				break
			}
		}
		if len(l.Members) == 0 {
			l.Stereo = false
		}
	}
	f.Leader = nil
}

func (c *Cluster) handle(s *Speaker, w http.ResponseWriter, cmd string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Log = append(c.Log, s.Name+" "+cmd)
	if s.MkII && mkiiLacks(cmd) {
		w.Write([]byte("unknown command"))
		return
	}
	ok := func() { w.Write([]byte("OK")) }
	js := func(v any) { json.NewEncoder(w).Encode(v) }
	arg := func(prefix string) string { return strings.TrimPrefix(cmd, prefix) }

	switch {
	case cmd == "getStatusEx":
		group := "0"
		if s.Leader != nil {
			group = "1"
		}
		project, fw := "WiiM_Fake_V2", "Linkplay.5.2.0"
		if s.MkII {
			project, fw = "A10MkII Speaker", "audiopro_a10-user 1.56 1.56 1.56.637743 test-keys"
		}
		js(map[string]string{"uuid": s.UUID, "DeviceName": s.Name, "group": group, "project": project,
			"firmware": fw, "RSSI": "-50"})
	case cmd == "getPlayerStatus":
		vol, mode, ch := s.Volume, "31", "0"
		if s.Leader != nil {
			mode = "99"
			if s.Leader.Stereo {
				ch = "2"
			}
		} else if s.Stereo {
			ch = "1"
		}
		js(map[string]string{"type": "0", "ch": ch, "mode": mode, "loop": strconv.Itoa(s.Loop), "status": s.State,
			"curpos": "60000", "totlen": "180000", "Title": "", "vol": strconv.Itoa(vol), "mute": b01(s.Muted)})
	case cmd == "getMetaInfo":
		js(map[string]any{"metaData": map[string]string{"title": "Test Song", "artist": "Test Artist", "album": "Test Album",
			"albumArtURI": "https://" + s.Host + "/art.png", "sampleRate": "44100", "bitDepth": "16", "bitRate": "320"}})
	case cmd == "multiroom:getSlaveList":
		var list []map[string]any
		for _, m := range s.Members {
			list = append(list, map[string]any{"name": m.Name, "uuid": m.UUID, "ip": m.Host, "volume": m.Volume, "mute": 0})
		}
		gt := -1
		if len(s.Members) > 0 {
			gt = 0
			if s.Stereo {
				gt = 2
			}
		}
		js(map[string]any{"slaves": len(list), "group_type": gt, "slave_list": list})
	case strings.HasPrefix(cmd, "ConnectMasterAp:JoinGroupMaster:eth"):
		target := strings.TrimSuffix(arg("ConnectMasterAp:JoinGroupMaster:eth"), ":wifi0.0.0.0")
		if target == "0" {
			c.leave(s)
		} else if l := c.byHost(target); l != nil {
			c.join(s, l)
		}
		ok()
	case strings.HasPrefix(cmd, "multiroom:SlaveKickout:"):
		if f := c.byHost(arg("multiroom:SlaveKickout:")); f != nil && f.Leader == s {
			c.leave(f)
		}
		ok()
	case strings.HasPrefix(cmd, "setPlayerCmd:slave_mute:"):
		for _, m := range s.Members {
			m.Muted = arg("setPlayerCmd:slave_mute:") == "mute"
		}
		ok()
	case cmd == "multiroom:Ungroup":
		for len(s.Members) > 0 {
			c.leave(s.Members[0])
		}
		ok()
	case strings.HasPrefix(cmd, "multiroom:SlaveVolume:"):
		parts := strings.Split(arg("multiroom:SlaveVolume:"), ":")
		if f := c.byHost(strings.Join(parts[:len(parts)-1], ":")); f != nil {
			f.Volume, _ = strconv.Atoi(parts[len(parts)-1])
		}
		ok()
	case strings.HasPrefix(cmd, "multiroom:SlaveMute:"):
		parts := strings.Split(arg("multiroom:SlaveMute:"), ":")
		if f := c.byHost(strings.Join(parts[:len(parts)-1], ":")); f != nil {
			f.Muted = parts[len(parts)-1] == "1"
		}
		ok()
	case strings.HasPrefix(cmd, "setPlayerCmd:vol:"):
		s.Volume, _ = strconv.Atoi(arg("setPlayerCmd:vol:"))
		if s.Stereo {
			for _, m := range s.Members {
				m.Volume = s.Volume
			}
		}
		ok()
	case strings.HasPrefix(cmd, "setPlayerCmd:mute:"):
		s.Muted = arg("setPlayerCmd:mute:") == "1"
		ok()
	case cmd == "setPlayerCmd:onepause":
		if s.State == "play" {
			s.State = "pause"
		} else {
			s.State = "play"
		}
		ok()
	case strings.HasPrefix(cmd, "setPlayerCmd:loopmode:"):
		n, _ := strconv.Atoi(arg("setPlayerCmd:loopmode:"))
		s.Loop = map[int]int{0: 4, 1: 1, 2: 2, 3: 3, -1: 0}[n]
		ok()
	case strings.HasPrefix(cmd, "setDeviceName:"):
		s.Name = arg("setDeviceName:")
		ok()
	case strings.HasPrefix(cmd, "setShutdown:"):
		s.Shutdown, _ = strconv.Atoi(arg("setShutdown:"))
		if s.Shutdown < 0 {
			s.Shutdown = 0
		}
		ok()
	case cmd == "getShutdown":
		w.Write([]byte(strconv.Itoa(s.Shutdown)))
	case strings.HasPrefix(cmd, "setChannelBalance:"):
		s.Balance, _ = strconv.ParseFloat(arg("setChannelBalance:"), 64)
		ok()
	case cmd == "getChannelBalance":
		w.Write([]byte(strconv.FormatFloat(s.Balance, 'f', 1, 64)))
	default:
		ok()
	}
}

// serveArt sends a 4×4 cover: red on top, blue below.
func serveArt(w http.ResponseWriter) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			c := color.RGBA{255, 0, 0, 255}
			if y >= 2 {
				c = color.RGBA{0, 0, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	w.Header().Set("Content-Type", "image/png")
	png.Encode(w, img)
}

func b01(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
