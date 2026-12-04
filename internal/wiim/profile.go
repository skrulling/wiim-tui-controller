package wiim

import (
	"context"
	"crypto/tls"
	_ "embed"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
)

// Profile is how wiim talks to a speaker.
type Profile int

const (
	// ProfileWiiM: the full HTTP API on port 443 (WiiM and most LinkPlay speakers).
	ProfileWiiM Profile = iota
	// ProfileMkII: the HTTP API on port 4443 with LinkPlay's client
	// certificate, for device info, grouping and settings, plus UPnP for
	// playback state, volume and track info, which that API lacks.
	// Audio Pro's second generation (A10 MkII, A15, C20, …) works this way.
	ProfileMkII
	// ProfileBasic: UPnP only, when neither HTTP API answers.
	ProfileBasic
)

func (p Profile) String() string {
	switch p {
	case ProfileMkII:
		return "linkplay-4443"
	case ProfileBasic:
		return "basic"
	}
	return "wiim"
}

// Feature is something only some speakers can do.
type Feature int

const (
	FeatureGroup    Feature = iota // join, leave, ungroup
	FeatureInput                   // switch inputs
	FeatureEQ                      // EQ presets
	FeaturePresets                 // preset slots
	FeatureBalance                 // left/right balance
	FeatureLight                   // status LED
	FeatureRename                  // change the speaker's name
	FeatureSleep                   // sleep timer
	FeatureReboot                  // restart
	FeaturePlayMode                // shuffle and repeat
)

// Has reports whether speakers with this profile support f.
func (p Profile) Has(f Feature) bool {
	switch p {
	case ProfileWiiM:
		return true
	case ProfileMkII:
		// Answered by the port-4443 API (EQ, presets, balance and play
		// mode answer "unknown command" there).
		switch f {
		case FeatureGroup, FeatureInput, FeatureRename, FeatureSleep, FeatureReboot:
			return true
		}
	}
	return false
}

//go:embed certs/linkplay_client.pem
var linkplayClientPEM []byte

// newCertClient is an HTTP client that presents LinkPlay's client
// certificate (see certs/README.md). The speakers' own certificate is
// self-signed, so it isn't checked, as for the port-443 API.
func newCertClient() *http.Client {
	cert, err := tls.X509KeyPair(linkplayClientPEM, linkplayClientPEM)
	if err != nil {
		panic("embedded LinkPlay certificate: " + err.Error())
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, //nolint:gosec // self-signed device cert
			Certificates:       []tls.Certificate{cert},
			MinVersion:         tls.VersionTLS10, // older LinkPlay firmware
		},
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}
	return &http.Client{Transport: tr, Timeout: 4 * time.Second}
}

// hostInfo is what discovery learned about how to reach a speaker.
type hostInfo struct {
	profile  Profile
	upnp     *upnpDevice // for ProfileMkII and ProfileBasic; nil until found
	upnpPort int         // from mDNS, for finding it again
}

func (c *Client) host(h string) *hostInfo {
	if v, ok := c.hosts.Load(h); ok {
		return v.(*hostInfo)
	}
	return nil
}

// ProfileOf is the profile discovery found for host (ProfileWiiM if unknown).
func (c *Client) ProfileOf(host string) Profile {
	if hi := c.host(host); hi != nil {
		return hi.profile
	}
	return ProfileWiiM
}

func (c *Client) setHost(host string, p Profile, d *upnpDevice, upnpPort int) {
	if p == ProfileWiiM {
		c.hosts.Delete(host)
		return
	}
	c.hosts.Store(host, &hostInfo{profile: p, upnp: d, upnpPort: upnpPort})
}

// ensureUPnP finds host's UPnP renderer if discovery couldn't.
func (c *Client) ensureUPnP(ctx context.Context, host string) {
	hi := c.host(host)
	if hi == nil || hi.upnp != nil {
		return
	}
	if d, _, err := c.probeUPnP(ctx, host, hi.upnpPort); err == nil {
		c.setHost(host, hi.profile, d, hi.upnpPort)
	}
}

// apiURL is where host's HTTP API lives for the given profile.
func apiURL(host string, p Profile) string {
	if p == ProfileMkII {
		if _, _, err := net.SplitHostPort(host); err != nil {
			host = net.JoinHostPort(host, "4443")
		}
	}
	return "https://" + host + "/httpapi.asp?command="
}

// unreachable reports whether err means the speaker didn't answer at all
// (off, asleep, or not allowed by the network), as opposed to answering
// in a way that isn't the WiiM API. Only the second is worth trying another
// way for: a slow WiiM must not be mistaken for a different kind of speaker.
func unreachable(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	s := err.Error()
	for _, m := range []string{"no route to host", "host is down", "network is unreachable", "i/o timeout", "unreachable host"} {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}
