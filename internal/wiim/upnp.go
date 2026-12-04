package wiim

// Basic control over UPnP, for LinkPlay speakers whose HTTP API is locked.
//
// Newer firmware on some LinkPlay speakers (for example older Audio Pro
// models, "security=https 3.0" in their mDNS record) only answers the HTTP
// API to apps that present the vendor's client certificate. Every LinkPlay
// speaker is also a standard UPnP/DLNA media renderer, which needs no
// certificate, so for those speakers this file covers what UPnP can do:
// volume, mute, play/pause/next/previous/seek and what's playing. Grouping,
// inputs, EQ, presets and device settings aren't available that way.

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SetUPnPAddress makes the client look for host's UPnP renderer at addr
// (ip:port) instead of the usual port. Used by tests, whose fake speakers
// serve the HTTP API and UPnP on separate ports of one address.
func (c *Client) SetUPnPAddress(host, addr string) { c.upnpAddrs.Store(host, addr) }

// ErrBasicControl is returned for features a basic-control speaker lacks.
var ErrBasicControl = errors.New("not available on this speaker (basic control only)")

// DefaultUPnPPort is where LinkPlay speakers serve UPnP.
const DefaultUPnPPort = 49152

type upnpDevice struct {
	base       string // http://ip:port
	transport  string // AVTransport control path
	rendering  string // RenderingControl control path
	name, udn  string
	modelLabel string
}

// upnp is host's UPnP renderer, if playback and volume go over UPnP.
func (c *Client) upnp(host string) *upnpDevice {
	if hi := c.host(host); hi != nil {
		return hi.upnp
	}
	return nil
}

// probeUPnP checks whether host is a LinkPlay media renderer on port (0 for
// the default, which is also tried if port fails) and returns it with what
// it says about itself.
func (c *Client) probeUPnP(ctx context.Context, host string, port int) (*upnpDevice, DeviceInfo, error) {
	if port <= 0 {
		port = DefaultUPnPPort
	}
	d, info, err := c.probeUPnPAt(ctx, host, port)
	if err != nil && port != DefaultUPnPPort {
		d, info, err = c.probeUPnPAt(ctx, host, DefaultUPnPPort)
	}
	return d, info, err
}

func (c *Client) probeUPnPAt(ctx context.Context, host string, port int) (*upnpDevice, DeviceInfo, error) {
	base := "http://" + net.JoinHostPort(host, strconv.Itoa(port))
	if a, ok := c.upnpAddrs.Load(host); ok {
		base = "http://" + a.(string)
	} else if _, _, err := net.SplitHostPort(host); err == nil {
		base = "http://" + host // the address already names a port
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/description.xml", nil)
	if err != nil {
		return nil, DeviceInfo{}, err
	}
	req.Close = true
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, DeviceInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, DeviceInfo{}, fmt.Errorf("UPnP description: %s", resp.Status)
	}
	var desc struct {
		Device struct {
			FriendlyName string `xml:"friendlyName"`
			Manufacturer string `xml:"manufacturer"`
			ModelName    string `xml:"modelName"`
			UDN          string `xml:"UDN"`
			UUID         string `xml:"uuid"`
			Services     []struct {
				Type    string `xml:"serviceType"`
				Control string `xml:"controlURL"`
			} `xml:"serviceList>service"`
		} `xml:"device"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&desc); err != nil {
		return nil, DeviceInfo{}, fmt.Errorf("UPnP description: %w", err)
	}
	d := &upnpDevice{base: base, name: strings.TrimSpace(desc.Device.FriendlyName), udn: desc.Device.UDN}
	for _, s := range desc.Device.Services {
		switch {
		case strings.Contains(s.Type, ":service:AVTransport:"):
			d.transport = s.Control
		case strings.Contains(s.Type, ":service:RenderingControl:"):
			d.rendering = s.Control
		}
	}
	if d.transport == "" || d.rendering == "" {
		return nil, DeviceInfo{}, fmt.Errorf("%s isn't a UPnP media renderer", host)
	}
	d.modelLabel = strings.TrimSpace(desc.Device.Manufacturer + " " + desc.Device.ModelName)

	uuid := strings.ToUpper(strings.TrimSpace(desc.Device.UUID))
	if uuid == "" { // UDN is uuid:FF98F0D9-E0BD-1204-C522-D972FF98F0D9
		uuid = strings.ToUpper(strings.ReplaceAll(strings.TrimPrefix(d.udn, "uuid:"), "-", ""))
		uuid = uuid[:min(24, len(uuid))]
	}
	return d, DeviceInfo{UUID: uuid, Name: d.name, Group: "0", Project: d.modelLabel}, nil
}

// soap calls a UPnP action and returns the response body.
func (c *Client) soap(ctx context.Context, d *upnpDevice, service, action, args string) ([]byte, error) {
	path := d.transport
	if service == "RenderingControl" {
		path = d.rendering
	}
	urn := "urn:schemas-upnp-org:service:" + service + ":1"
	body := `<?xml version="1.0" encoding="utf-8"?>` +
		`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">` +
		`<s:Body><u:` + action + ` xmlns:u="` + urn + `"><InstanceID>0</InstanceID>` + args +
		`</u:` + action + `></s:Body></s:Envelope>`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.base+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPACTION", `"`+urn+"#"+action+`"`)
	// The speakers' UPnP server drops kept-alive connections without
	// warning, and Go won't retry a POST on a dead one: use a fresh one.
	req.Close = true
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		msg := xmlText(out, "errorDescription")
		if msg == "" {
			msg = xmlText(out, "faultstring")
		}
		if msg == "" {
			msg = resp.Status
		}
		return nil, fmt.Errorf("%s: %s", action, msg)
	}
	return out, nil
}

// xmlText returns the text of the first <tag> element (any namespace) in b.
func xmlText(b []byte, tag string) string {
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.Strict = false // track titles sometimes carry a bare &
	for {
		t, err := dec.Token()
		if err != nil {
			return ""
		}
		if se, ok := t.(xml.StartElement); ok && se.Name.Local == tag {
			var s string
			if dec.DecodeElement(&s, &se) == nil {
				return strings.TrimSpace(s)
			}
			return ""
		}
	}
}

// track is what GetPositionInfo says about the current track.
type track struct {
	meta     MetaInfo
	source   string // the <res> URI, e.g. spotify:track:…
	position time.Duration
	duration time.Duration
}

func (c *Client) upnpTrack(ctx context.Context, d *upnpDevice) (track, error) {
	b, err := c.soap(ctx, d, "AVTransport", "GetPositionInfo", "")
	if err != nil {
		return track{}, err
	}
	t := track{position: hms(xmlText(b, "RelTime")), duration: hms(xmlText(b, "TrackDuration"))}
	// TrackMetaData is DIDL-Lite XML, escaped inside the SOAP reply; the
	// decoder has already unescaped it once.
	didl := []byte(xmlText(b, "TrackMetaData"))
	if len(didl) == 0 || string(didl) == "NOT_IMPLEMENTED" {
		return t, nil
	}
	get := func(tag string) string { return cleanMeta(html.UnescapeString(xmlText(didl, tag))) }
	t.meta = MetaInfo{
		Title:      get("title"),
		Artist:     get("artist"),
		Album:      get("album"),
		ArtURL:     get("albumArtURI"),
		SampleRate: get("rate_hz"),
		BitDepth:   get("format_s"),
		BitRate:    get("bitrate"),
	}
	t.source = get("res")
	return t, nil
}

// hms parses "0:03:14" or "00:03:14.000".
func hms(s string) time.Duration {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 3 {
		return 0
	}
	h, _ := strconv.Atoi(parts[0])
	m, _ := strconv.Atoi(parts[1])
	sec, _ := strconv.ParseFloat(parts[2], 64)
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(sec*float64(time.Second))
}

func fmtHMS(d time.Duration) string {
	d = max(0, d)
	s := int(d.Seconds())
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

// ModeStreaming is the Status.Mode of a basic speaker playing something
// whose source can't be told from UPnP.
const ModeStreaming = -1

func (c *Client) upnpStatus(ctx context.Context, d *upnpDevice) (Status, error) {
	b, err := c.soap(ctx, d, "AVTransport", "GetTransportInfo", "")
	if err != nil {
		return Status{}, err
	}
	st := Status{Loop: 4}
	switch xmlText(b, "CurrentTransportState") {
	case "PLAYING":
		st.State = "play"
	case "PAUSED_PLAYBACK", "PAUSED_RECORDING":
		st.State = "pause"
	case "TRANSITIONING":
		st.State = "loading"
	default:
		st.State = "stop"
	}
	if b, err := c.soap(ctx, d, "RenderingControl", "GetVolume", "<Channel>Master</Channel>"); err == nil {
		st.Volume = atoi(xmlText(b, "CurrentVolume"))
	} else {
		return Status{}, err
	}
	if b, err := c.soap(ctx, d, "RenderingControl", "GetMute", "<Channel>Master</Channel>"); err == nil {
		st.Muted = xmlText(b, "CurrentMute") == "1"
	}
	if st.State != "stop" {
		if t, err := c.upnpTrack(ctx, d); err == nil {
			st.Position, st.Duration = t.position, t.duration
			st.Title, st.Artist, st.Album = t.meta.Title, t.meta.Artist, t.meta.Album
			st.Mode = sourceMode(t.source)
		}
	}
	return st, nil
}

// sourceMode guesses the source from the track URI.
func sourceMode(uri string) int {
	switch u := strings.ToLower(uri); {
	case strings.HasPrefix(u, "spotify:"):
		return 31
	case strings.Contains(u, "tidal"):
		return 32
	case strings.HasPrefix(u, "http"):
		return 2 // DLNA
	}
	return ModeStreaming
}

func (c *Client) upnpCall(ctx context.Context, host, service, action, args string) error {
	_, err := c.soap(ctx, c.upnp(host), service, action, args)
	return err
}

func (c *Client) upnpTogglePlay(ctx context.Context, host string) error {
	st, err := c.upnpStatus(ctx, c.upnp(host))
	if err != nil {
		return err
	}
	if st.Playing() {
		return c.upnpCall(ctx, host, "AVTransport", "Pause", "")
	}
	return c.upnpCall(ctx, host, "AVTransport", "Play", "<Speed>1</Speed>")
}
