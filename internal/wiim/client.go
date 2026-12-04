// Package wiim talks to WiiM (LinkPlay) speakers over their local HTTPS API:
// https://<ip>/httpapi.asp?command=...
//
// Official reference: "HTTP API for WiiM Products" (wiimhome.com).
package wiim

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client sends commands to speakers. The speakers use a self-signed
// certificate, so certificate checks are skipped; requests only go to
// addresses on the local network that were discovered or given by the user.
type Client struct {
	http     *http.Client
	certHTTP *http.Client // presents LinkPlay's client certificate (port 4443)
	hosts    sync.Map     // host -> *hostInfo, for speakers that aren't plain WiiM
	// host -> ip:port of its UPnP renderer, when not the usual port (tests)
	upnpAddrs sync.Map
}

func NewClient() *Client {
	tr := &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // self-signed device cert
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}
	return &Client{http: &http.Client{Transport: tr, Timeout: 4 * time.Second}, certHTTP: newCertClient()}
}

// Command runs a raw API command and returns the response body.
func (c *Client) Command(ctx context.Context, host, cmd string) ([]byte, error) {
	p := c.ProfileOf(host)
	if p == ProfileBasic {
		return nil, ErrBasicControl
	}
	return c.commandAs(ctx, host, p, cmd)
}

// commandAs sends cmd the way a speaker with profile p expects.
func (c *Client) commandAs(ctx context.Context, host string, p Profile, cmd string) ([]byte, error) {
	// The API expects ':' literally, so only escape what can't go in a URL
	// (e.g. spaces in EQ names like "Bass Booster").
	esc := strings.NewReplacer(" ", "%20", "&", "%26", "#", "%23", "+", "%2B", "%", "%25", "\"", "%22", "<", "%3C", ">", "%3E")
	hc := c.http
	if p == ProfileMkII {
		hc = c.certHTTP
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL(host, p)+esc.Replace(cmd), nil)
	if err != nil {
		return nil, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", cmd, resp.StatusCode)
	}
	if strings.TrimSpace(string(body)) == "unknown command" {
		return nil, fmt.Errorf("%s: %w", cmd, ErrUnsupported)
	}
	return body, nil
}

// ErrUnsupported is returned when a speaker doesn't know a command.
var ErrUnsupported = errors.New("this speaker doesn't support that")

func (c *Client) commandJSON(ctx context.Context, host, cmd string, v any) error {
	body, err := c.Command(ctx, host, cmd)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("%s: unexpected reply %q", cmd, truncate(string(body), 80))
	}
	return nil
}

// expectOK runs a command whose reply is "OK" or {"status":"OK"}.
func (c *Client) expectOK(ctx context.Context, host, cmd string) error {
	body, err := c.Command(ctx, host, cmd)
	if err != nil {
		return err
	}
	s := strings.TrimSpace(string(body))
	if s == "OK" || strings.Contains(s, `"OK"`) {
		return nil
	}
	return fmt.Errorf("%s: %s", cmd, truncate(s, 80))
}

// ---- Device info ------------------------------------------------------------

// DeviceInfo is the useful part of getStatusEx.
type DeviceInfo struct {
	UUID       string `json:"uuid"`       // 24 hex chars; same id as in group lists
	Name       string `json:"DeviceName"` //
	GroupName  string `json:"GroupName"`  //
	Group      string `json:"group"`      // "0" main/standalone, "1" follower
	Firmware   string `json:"firmware"`   //
	Project    string `json:"project"`    // model, e.g. WiiM_Sound_Lite_V2
	MAC        string `json:"MAC"`        //
	RSSI       string `json:"RSSI"`       // Wi-Fi signal, dBm
	Internet   string `json:"internet"`   //
	PresetKeys string `json:"preset_key"` // number of preset slots
}

func (d DeviceInfo) IsFollower() bool { return d.Group == "1" }

func (c *Client) DeviceInfo(ctx context.Context, host string) (DeviceInfo, error) {
	return c.deviceInfoAs(ctx, host, c.ProfileOf(host))
}

func (c *Client) deviceInfoAs(ctx context.Context, host string, p Profile) (DeviceInfo, error) {
	var d DeviceInfo
	body, err := c.commandAs(ctx, host, p, "getStatusEx")
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(body, &d); err != nil {
		return d, fmt.Errorf("getStatusEx: unexpected reply %q", truncate(string(body), 80))
	}
	d.UUID = strings.ToUpper(d.UUID)
	return d, nil
}

// ---- Playback status --------------------------------------------------------

type rawStatus struct {
	Type   string `json:"type"`
	Ch     string `json:"ch"`
	Mode   string `json:"mode"`
	Loop   string `json:"loop"`
	EQ     string `json:"eq"`
	Status string `json:"status"`
	CurPos string `json:"curpos"`
	TotLen string `json:"totlen"`
	Title  string `json:"Title"`
	Artist string `json:"Artist"`
	Album  string `json:"Album"`
	Vol    string `json:"vol"`
	Mute   string `json:"mute"`
}

// Status is getPlayerStatus, with numbers parsed.
type Status struct {
	State    string        // stop, play, loading, pause
	Mode     int           // source, see SourceName
	Loop     int           // shuffle/repeat, see PlayMode
	Channel  int           // 0 stereo, 1 left, 2 right
	Volume   int           // 0–100
	Muted    bool          //
	Position time.Duration //
	Duration time.Duration //
	Title    string        // may be empty; prefer MetaInfo
	Artist   string        //
	Album    string        //
}

// Playing is true while playing or loading the next track.
func (s Status) Playing() bool { return s.State == "play" || s.State == "loading" }

func (c *Client) Status(ctx context.Context, host string) (Status, error) {
	c.ensureUPnP(ctx, host)
	if d := c.upnp(host); d != nil {
		return c.upnpStatus(ctx, d)
	}
	var r rawStatus
	if err := c.commandJSON(ctx, host, "getPlayerStatus", &r); err != nil {
		return Status{}, err
	}
	return Status{
		State:    r.Status,
		Mode:     atoi(r.Mode),
		Loop:     atoi(r.Loop),
		Channel:  atoi(r.Ch),
		Volume:   atoi(r.Vol),
		Muted:    r.Mute == "1",
		Position: time.Duration(atoi(r.CurPos)) * time.Millisecond,
		Duration: time.Duration(atoi(r.TotLen)) * time.Millisecond,
		Title:    unhex(r.Title),
		Artist:   unhex(r.Artist),
		Album:    unhex(r.Album),
	}, nil
}

// SourceName turns the documented `mode` number into a label.
func SourceName(mode int) string {
	switch {
	case mode == ModeStreaming:
		return "Streaming"
	case mode == 0:
		return "Idle"
	case mode == 1:
		return "AirPlay"
	case mode == 2:
		return "DLNA"
	case mode == 11:
		return "USB"
	case mode == 16:
		return "SD card"
	case mode >= 10 && mode <= 19:
		return "Network"
	case mode == 31:
		return "Spotify"
	case mode == 32:
		return "TIDAL"
	case mode == 40:
		return "Line-in"
	case mode == 41:
		return "Bluetooth"
	case mode == 42:
		return "External storage"
	case mode == 43:
		return "Optical"
	case mode == 50:
		return "Mirror"
	case mode == 60:
		return "Voice mail"
	case mode == 99:
		return "Grouped"
	}
	return fmt.Sprintf("Mode %d", mode)
}

// ---- Track metadata ---------------------------------------------------------

type MetaInfo struct {
	Title      string
	Artist     string
	Album      string
	SampleRate string // Hz, e.g. "44100"
	BitDepth   string // e.g. "16"
	BitRate    string // kbps, e.g. "320"
	ArtURL     string // cover image, when the source gives one
}

func (c *Client) MetaInfo(ctx context.Context, host string) (MetaInfo, error) {
	if d := c.upnp(host); d != nil {
		t, err := c.upnpTrack(ctx, d)
		return t.meta, err
	}
	// Some keys in the official example carry a trailing space
	// ("albumArtURI ", "sampleRate "), so read them loosely.
	var r struct {
		MetaData map[string]string `json:"metaData"`
	}
	if err := c.commandJSON(ctx, host, "getMetaInfo", &r); err != nil {
		return MetaInfo{}, err
	}
	get := func(k string) string {
		for key, v := range r.MetaData {
			if strings.EqualFold(strings.TrimSpace(key), k) {
				return cleanMeta(v)
			}
		}
		return ""
	}
	return MetaInfo{
		Title:      get("title"),
		Artist:     get("artist"),
		Album:      get("album"),
		SampleRate: get("sampleRate"),
		BitDepth:   get("bitDepth"),
		BitRate:    get("bitRate"),
		ArtURL:     get("albumArtURI"),
	}, nil
}

// ---- Groups (undocumented) -------------------------------------------------

type GroupMember struct {
	Name   string `json:"name"`
	UUID   string `json:"uuid"`
	IP     string `json:"ip"`
	Volume int    `json:"volume"`
	Mute   int    `json:"mute"`
}

// Group is what a main speaker reports about its followers
// (multiroom:getSlaveList, not in the official docs).
type Group struct {
	// Type is 2 for a stereo pair on current firmware; other values are
	// ordinary multiroom groups or none (-1).
	Type    int           `json:"group_type"`
	Members []GroupMember `json:"slave_list"`
}

func (g Group) IsStereoPair() bool { return g.Type == 2 && len(g.Members) > 0 }

func (c *Client) Group(ctx context.Context, host string) (Group, error) {
	var g Group
	if err := c.commandJSON(ctx, host, "multiroom:getSlaveList", &g); err != nil {
		return Group{}, err
	}
	for i := range g.Members {
		g.Members[i].UUID = strings.ToUpper(g.Members[i].UUID)
	}
	return g, nil
}

// ---- Control ----------------------------------------------------------------

func (c *Client) SetVolume(ctx context.Context, host string, v int) error {
	if c.upnp(host) != nil {
		return c.upnpCall(ctx, host, "RenderingControl", "SetVolume",
			fmt.Sprintf("<Channel>Master</Channel><DesiredVolume>%d</DesiredVolume>", clamp(v, 0, 100)))
	}
	return c.expectOK(ctx, host, fmt.Sprintf("setPlayerCmd:vol:%d", clamp(v, 0, 100)))
}

// SetMute also mutes a group's followers when sent to the main speaker.
func (c *Client) SetMute(ctx context.Context, host string, muted bool) error {
	n := 0
	if muted {
		n = 1
	}
	if c.upnp(host) != nil {
		err := c.upnpCall(ctx, host, "RenderingControl", "SetMute",
			fmt.Sprintf("<Channel>Master</Channel><DesiredMute>%d</DesiredMute>", n))
		if err == nil && c.ProfileOf(host) == ProfileMkII {
			// UPnP mutes only this speaker; on a WiiM, muting the main
			// speaker mutes its group, so do that too. Harmless when it has
			// no followers; ignored if the speaker doesn't know it.
			word := "unmute"
			if muted {
				word = "mute"
			}
			c.Command(ctx, host, "setPlayerCmd:slave_mute:"+word) //nolint:errcheck
		}
		return err
	}
	return c.expectOK(ctx, host, fmt.Sprintf("setPlayerCmd:mute:%d", n))
}

func (c *Client) TogglePlay(ctx context.Context, host string) error {
	if c.upnp(host) != nil {
		return c.upnpTogglePlay(ctx, host)
	}
	return c.expectOK(ctx, host, "setPlayerCmd:onepause")
}
func (c *Client) Play(ctx context.Context, host string) error {
	if c.upnp(host) != nil {
		return c.upnpCall(ctx, host, "AVTransport", "Play", "<Speed>1</Speed>")
	}
	return c.expectOK(ctx, host, "setPlayerCmd:resume")
}
func (c *Client) Pause(ctx context.Context, host string) error {
	if c.upnp(host) != nil {
		return c.upnpCall(ctx, host, "AVTransport", "Pause", "")
	}
	return c.expectOK(ctx, host, "setPlayerCmd:pause")
}
func (c *Client) Next(ctx context.Context, host string) error {
	if c.upnp(host) != nil {
		return c.upnpCall(ctx, host, "AVTransport", "Next", "")
	}
	return c.expectOK(ctx, host, "setPlayerCmd:next")
}
func (c *Client) Prev(ctx context.Context, host string) error {
	if c.upnp(host) != nil {
		return c.upnpCall(ctx, host, "AVTransport", "Previous", "")
	}
	return c.expectOK(ctx, host, "setPlayerCmd:prev")
}

// Inputs that setPlayerCmd:switchmode accepts. Not every model has every input.
var Inputs = []struct{ Name, Mode string }{
	{"Wi-Fi", "wifi"},
	{"Bluetooth", "bluetooth"},
	{"Line-in", "line-in"},
	{"Optical", "optical"},
	{"USB", "udisk"},
}

func (c *Client) SwitchInput(ctx context.Context, host, mode string) error {
	return c.expectOK(ctx, host, "setPlayerCmd:switchmode:"+mode)
}

// ---- EQ ---------------------------------------------------------------------

func (c *Client) EQList(ctx context.Context, host string) ([]string, error) {
	var list []string
	err := c.commandJSON(ctx, host, "EQGetList", &list)
	return list, err
}

func (c *Client) EQLoad(ctx context.Context, host, name string) error {
	return c.expectOK(ctx, host, "EQLoad:"+name)
}

func (c *Client) EQOff(ctx context.Context, host string) error {
	return c.expectOK(ctx, host, "EQOff")
}

// ---- Presets ----------------------------------------------------------------

type Preset struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
	Source string `json:"source"`
}

func (c *Client) Presets(ctx context.Context, host string) ([]Preset, error) {
	var r struct {
		PresetList []Preset `json:"preset_list"`
	}
	err := c.commandJSON(ctx, host, "getPresetInfo", &r)
	return r.PresetList, err
}

func (c *Client) PlayPreset(ctx context.Context, host string, n int) error {
	_, err := c.Command(ctx, host, fmt.Sprintf("MCUKeyShortClick:%d", n))
	return err
}

// ---- helpers ----------------------------------------------------------------

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// unhex decodes the hex-encoded Title/Artist/Album fields of getPlayerStatus.
func unhex(s string) string {
	b, err := hex.DecodeString(s)
	if err != nil {
		return cleanMeta(s)
	}
	return cleanMeta(string(b))
}

func cleanMeta(s string) string {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "unknown") || strings.EqualFold(s, "unknow") || s == "un_known" {
		return ""
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
