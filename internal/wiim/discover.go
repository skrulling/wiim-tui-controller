package wiim

import (
	"context"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/grandcat/zeroconf"
)

// Speaker is one WiiM device on the network.
type Speaker struct {
	Name      string
	Host      string // IPv4 address
	Info      DeviceInfo
	Group     Group // main speakers only: who follows it
	Followers []GroupMember
	Profile   Profile // how wiim talks to it, and so what it can do
}

func (s Speaker) IsFollower() bool { return s.Info.IsFollower() }

// IsBasic is true for speakers controlled over UPnP only.
func (s Speaker) IsBasic() bool { return s.Profile == ProfileBasic }

// Has reports whether wiim can do f on this speaker.
func (s Speaker) Has(f Feature) bool { return s.Profile.Has(f) }

// Model is a readable model name, e.g. "WiiM Sound Lite" from "WiiM_Sound_Lite_V2".
func (s Speaker) Model() string {
	if s.IsBasic() && s.Info.Project == "" {
		return "LinkPlay speaker"
	}
	p := strings.ReplaceAll(s.Info.Project, "_", " ")
	for _, suffix := range []string{" V2", " V3", " V1"} {
		p = strings.TrimSuffix(p, suffix)
	}
	return p
}

// Discover finds speakers via Bonjour/mDNS (service _linkplay._tcp) and,
// optionally, at extra addresses. It then asks each one for its device info
// and group, in parallel, and works out each one's Profile: the HTTP API on
// port 443 (WiiM), on port 4443 with LinkPlay's client certificate plus UPnP
// (e.g. Audio Pro MkII), or UPnP only.
func Discover(ctx context.Context, c *Client, timeout time.Duration, extraHosts []string) ([]Speaker, error) {
	hosts := map[string]found{} // host -> name and UPnP port from mDNS
	for _, h := range extraHosts {
		if h = strings.TrimSpace(h); h != "" {
			hosts[h] = found{}
		}
	}

	if timeout > 0 {
		seen, err := browse(ctx, timeout)
		if err != nil && len(hosts) == 0 {
			return nil, err
		}
		for h, f := range seen {
			hosts[h] = f
		}
	}

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		speakers []Speaker
	)
	for host, f := range hosts {
		wg.Add(1)
		go func(host string, f found) {
			defer wg.Done()
			s, ok := c.identify(ctx, host, f)
			if !ok {
				return
			}
			mu.Lock()
			speakers = append(speakers, s)
			mu.Unlock()
		}(host, f)
	}
	wg.Wait()

	Sort(speakers)
	return speakers, nil
}

// identify works out how to talk to host and what it is. ok is false if it
// isn't a speaker wiim can use, or didn't answer.
func (c *Client) identify(ctx context.Context, host string, f found) (s Speaker, ok bool) {
	profile := ProfileWiiM
	var dev *upnpDevice
	info, err := c.deviceInfoAs(ctx, host, ProfileWiiM)
	if err != nil {
		if unreachable(err) {
			return s, false // off or slow: don't mistake it for another kind
		}
		// It answered on 443, so it's on: whatever happens on 4443
		// (refused, wrong certificate, or silence), UPnP is still worth a try.
		if info, err = c.deviceInfoAs(ctx, host, ProfileMkII); err == nil {
			profile = ProfileMkII
		} else {
			profile = ProfileBasic
		}
		d, uinfo, uerr := c.probeUPnP(ctx, host, f.port)
		switch {
		case uerr == nil:
			dev = d
			if profile == ProfileBasic {
				info = uinfo
			}
		case profile == ProfileBasic:
			return s, false // nothing wiim can use
		}
		// A MkII whose UPnP didn't answer this time is kept; Status
		// tries UPnP again on the next refresh.
	}
	c.setHost(host, profile, dev, f.port)

	s = Speaker{Name: f.name, Host: host, Info: info, Profile: profile}
	if info.Name != "" {
		s.Name = info.Name
	}
	if s.Has(FeatureGroup) && !info.IsFollower() {
		s.Group, _ = c.Group(ctx, host)
		s.Followers = s.Group.Members
	}
	return s, true
}

// Sort orders main speakers by name, each followed by its followers.
func Sort(speakers []Speaker) {
	leaderOf := map[string]string{} // follower uuid -> leader name
	for _, s := range speakers {
		for _, f := range s.Followers {
			leaderOf[f.UUID] = s.Name
		}
	}
	key := func(s Speaker) string {
		if l, ok := leaderOf[s.Info.UUID]; ok {
			return strings.ToLower(l) + "\x01" + strings.ToLower(s.Name)
		}
		return strings.ToLower(s.Name)
	}
	sort.SliceStable(speakers, func(i, j int) bool { return key(speakers[i]) < key(speakers[j]) })
}

type found struct {
	name string
	port int // the service port, which is the UPnP port on LinkPlay speakers
}

func browse(ctx context.Context, timeout time.Duration) (map[string]found, error) {
	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		return nil, err
	}
	entries := make(chan *zeroconf.ServiceEntry)
	out := map[string]found{}
	done := make(chan struct{})
	go func() {
		for e := range entries {
			if ip := firstIPv4(e.AddrIPv4); ip != "" {
				out[ip] = found{name: unescapeInstance(e.Instance), port: e.Port}
			}
		}
		close(done)
	}()

	bctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := resolver.Browse(bctx, "_linkplay._tcp", "local.", entries); err != nil {
		return nil, err
	}
	<-bctx.Done()
	<-done
	return out, nil
}

func firstIPv4(ips []net.IP) string {
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
	}
	return ""
}

// unescapeInstance turns "WiiM\ Sound\ Lite\ 1" into "WiiM Sound Lite 1".
func unescapeInstance(s string) string {
	return strings.ReplaceAll(s, `\ `, " ")
}
