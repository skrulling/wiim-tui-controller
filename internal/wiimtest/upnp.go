package wiimtest

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// AddBasic starts a fake speaker whose HTTP API is locked: it answers only
// UPnP, over plain HTTP, like older Audio Pro speakers. HTTPS requests to it
// fail the TLS handshake.
func (c *Cluster) AddBasic(t *testing.T, name string) *Speaker {
	s := &Speaker{Name: name, UUID: fmt.Sprintf("FF9900000000000000000%03X", len(c.speakers)), Volume: 20, State: "stop", Loop: 4, Basic: true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.handleUPnP(s, w, r)
	}))
	t.Cleanup(srv.Close)
	s.Host = strings.TrimPrefix(srv.URL, "http://")
	c.mu.Lock()
	c.speakers = append(c.speakers, s)
	c.mu.Unlock()
	return s
}

var argRe = regexp.MustCompile(`<(Desired\w+|Target)>([^<]*)<`)

func (c *Cluster) handleUPnP(s *Speaker, w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/art.png" {
		serveArt(w)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if r.URL.Path == "/description.xml" {
		c.Log = append(c.Log, s.Name+" description")
		fmt.Fprintf(w, `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device>
<deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType><friendlyName>%s</friendlyName>
<manufacturer></manufacturer><modelName></modelName><UDN>uuid:%s</UDN><uuid>%s</uuid><serviceList>
<service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><controlURL>/upnp/control/rendertransport1</controlURL></service>
<service><serviceType>urn:schemas-upnp-org:service:RenderingControl:1</serviceType><controlURL>/upnp/control/rendercontrol1</controlURL></service>
</serviceList></device></root>`, s.Name, s.UUID, s.UUID)
		return
	}
	action := r.Header.Get("SOAPACTION")
	action = strings.Trim(action[strings.LastIndex(action, "#")+1:], `"`)
	body, _ := io.ReadAll(r.Body)
	arg := ""
	if m := argRe.FindSubmatch(body); m != nil {
		arg = string(m[2])
	}
	c.Log = append(c.Log, s.Name+" UPnP:"+action+" "+arg)
	reply := func(inner string) {
		fmt.Fprintf(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:%sResponse xmlns:u="urn:x">%s</u:%sResponse></s:Body></s:Envelope>`, action, inner, action)
	}
	switch action {
	case "GetTransportInfo":
		st := map[string]string{"play": "PLAYING", "pause": "PAUSED_PLAYBACK"}[s.State]
		if st == "" {
			st = "STOPPED"
		}
		reply("<CurrentTransportState>" + st + "</CurrentTransportState>")
	case "GetVolume":
		reply("<CurrentVolume>" + strconv.Itoa(s.Volume) + "</CurrentVolume>")
	case "GetMute":
		reply("<CurrentMute>" + b01(s.Muted) + "</CurrentMute>")
	case "GetPositionInfo":
		didl := `<DIDL-Lite xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/" xmlns:song="www.wiimu.com/song/" xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/"><item id="0">` +
			`<song:rate_hz>48000</song:rate_hz><song:format_s>24</song:format_s><song:bitrate>0</song:bitrate>` +
			`<res>spotify:track:abc</res><dc:title>Basic &amp;amp; Song</dc:title><upnp:artist>UPnP Artist</upnp:artist>` +
			`<upnp:album>UPnP Album</upnp:album><upnp:albumArtURI>http://` + s.Host + `/art.png</upnp:albumArtURI></item></DIDL-Lite>`
		reply("<Track>1</Track><TrackDuration>0:03:00</TrackDuration><TrackMetaData>" + html.EscapeString(didl) +
			"</TrackMetaData><RelTime>" + fmtHMS(s.Position) + "</RelTime>")
	case "SetVolume":
		s.Volume, _ = strconv.Atoi(arg)
		reply("")
	case "SetMute":
		s.Muted = arg == "1"
		reply("")
	case "Play":
		s.State = "play"
		reply("")
	case "Pause":
		s.State = "pause"
		reply("")
	case "Next", "Previous":
		s.Position = 0
		reply("")
	case "Seek":
		var h, m, sec int
		fmt.Sscanf(arg, "%d:%d:%d", &h, &m, &sec)
		s.Position = time.Duration(h*3600+m*60+sec) * time.Second
		reply("")
	default:
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultstring>UPnPError</faultstring><detail><UPnPError><errorCode>401</errorCode><errorDescription>Invalid Action</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
	}
}

func fmtHMS(d time.Duration) string {
	s := int(d.Seconds())
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}
