package wiim_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/skrulling/wiim-tui-controller/internal/wiim"
	"github.com/skrulling/wiim-tui-controller/internal/wiimtest"
)

func TestBasicSpeakerOverUPnP(t *testing.T) {
	cl := wiimtest.New(t, "Kitchen")
	ap := cl.AddBasic(t, "Big Boi")
	c := wiim.NewClient()
	ctx := context.Background()

	sp, err := wiim.Discover(ctx, c, 0, cl.Hosts())
	if err != nil || len(sp) != 2 {
		t.Fatalf("discover: %v %+v", err, sp)
	}
	var b wiim.Speaker
	for _, s := range sp {
		if s.Name == "Big Boi" {
			b = s
		} else if s.IsBasic() {
			t.Errorf("%s marked basic", s.Name)
		}
	}
	if !b.IsBasic() || b.Host != ap.Host || b.Info.UUID != ap.UUID || b.Model() != "LinkPlay speaker" || b.IsFollower() {
		t.Fatalf("basic speaker not found right: %+v", b)
	}

	// Status and track details come from UPnP.
	ap.State, ap.Position = "play", 75*time.Second
	st, err := c.Status(ctx, b.Host)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Playing() || st.Volume != 20 || st.Position != 75*time.Second || st.Duration != 3*time.Minute ||
		wiim.SourceName(st.Mode) != "Spotify" || st.Title != "Basic & Song" {
		t.Errorf("status %+v", st)
	}
	meta, err := c.MetaInfo(ctx, b.Host)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Artist != "UPnP Artist" || meta.Album != "UPnP Album" || meta.SampleRate != "48000" ||
		meta.BitDepth != "24" || meta.ArtURL != "http://"+ap.Host+"/art.png" {
		t.Errorf("meta %+v", meta)
	}
	if img, err := c.AlbumArt(ctx, meta.ArtURL); err != nil || img == nil {
		t.Errorf("art: %v", err)
	}

	// Controls.
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(c.SetVolume(ctx, b.Host, 33))
	must(c.SetMute(ctx, b.Host, true))
	must(c.TogglePlay(ctx, b.Host)) // playing -> paused
	must(c.Seek(ctx, b.Host, 2*time.Minute+5*time.Second))
	if ap.Volume != 33 || !ap.Muted || ap.State != "pause" || ap.Position != 125*time.Second {
		t.Errorf("fake after controls: vol %d muted %v state %s pos %v", ap.Volume, ap.Muted, ap.State, ap.Position)
	}
	must(c.Play(ctx, b.Host))
	must(c.Next(ctx, b.Host))
	must(c.Prev(ctx, b.Host))
	if ap.State != "play" {
		t.Errorf("state %s after Play", ap.State)
	}

	// Everything else is refused without asking the speaker.
	before := len(cl.Log)
	for _, err := range []error{
		func() error { _, err := c.EQList(ctx, b.Host); return err }(),
		c.SwitchInput(ctx, b.Host, "wifi"),
		c.JoinGroup(ctx, b.Host, "10.0.0.1"),
		c.Rename(ctx, b.Host, "New"),
	} {
		if !errors.Is(err, wiim.ErrBasicControl) {
			t.Errorf("want ErrBasicControl, got %v", err)
		}
	}
	if len(cl.Log) != before {
		t.Errorf("refused commands reached the speaker: %v", cl.Log[before:])
	}

	// Nothing listening: not a speaker.
	if sp, _ := wiim.Discover(ctx, c, 0, []string{"127.0.0.1:1"}); len(sp) != 0 {
		t.Errorf("found %+v at a closed port", sp)
	}
}

func TestMkIISpeaker(t *testing.T) {
	cl := wiimtest.New(t, "Kitchen")
	boi := cl.AddMkII(t, "Big Boi")
	ost := cl.AddMkII(t, "Tak Øst")
	cl.Join("Tak Øst", "Big Boi")
	boi.State = "play"
	c := wiim.NewClient()
	for h, a := range cl.UPnPAddrs() {
		c.SetUPnPAddress(h, a)
	}
	ctx := context.Background()

	sp, err := wiim.Discover(ctx, c, 0, cl.Hosts())
	if err != nil || len(sp) != 3 {
		t.Fatalf("discover: %v %+v", err, sp)
	}
	byName := map[string]wiim.Speaker{}
	for _, s := range sp {
		byName[s.Name] = s
	}
	b, o := byName["Big Boi"], byName["Tak Øst"]
	if byName["Kitchen"].Profile != wiim.ProfileWiiM || b.Profile != wiim.ProfileMkII || o.Profile != wiim.ProfileMkII {
		t.Fatalf("profiles: %+v", sp)
	}
	if b.Model() != "A10MkII Speaker" || !o.IsFollower() || len(b.Followers) != 1 || b.Followers[0].UUID != ost.UUID {
		t.Errorf("group or model wrong: %+v / %+v", b, o)
	}
	if !b.Has(wiim.FeatureGroup) || !b.Has(wiim.FeatureSleep) || b.Has(wiim.FeatureEQ) || b.Has(wiim.FeaturePlayMode) {
		t.Error("MkII features wrong")
	}

	// Playback state and volume over UPnP.
	st, err := c.Status(ctx, b.Host)
	if err != nil || !st.Playing() || st.Title != "Basic & Song" {
		t.Fatalf("status %+v %v", st, err)
	}
	before := len(cl.Log)
	if err := c.SetFollowerVolume(ctx, b.Host, o.Host, 40); err != nil {
		t.Fatal(err)
	}
	if ost.Volume != 40 || cl.Log[before] != "Tak Øst UPnP:SetVolume 40" {
		t.Errorf("follower volume: %d via %v", ost.Volume, cl.Log[before:])
	}

	// Settings and grouping over the certificate API.
	if err := c.SetSleepTimer(ctx, b.Host, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	if d, err := c.SleepTimer(ctx, b.Host); err != nil || d != 30*time.Minute {
		t.Errorf("sleep timer %v %v", d, err)
	}
	if _, err := c.EQList(ctx, b.Host); !errors.Is(err, wiim.ErrUnsupported) {
		t.Errorf("EQ on MkII: %v", err)
	}
	if err := c.RemoveFromGroup(ctx, b.Host, o.Host); err != nil {
		t.Fatal(err)
	}
	if ost.Leader != nil {
		t.Error("Tak Øst still grouped")
	}
}

// Muting a MkII main speaker mutes its group, like on a WiiM.
func TestMkIIGroupMute(t *testing.T) {
	cl := wiimtest.New(t)
	boi := cl.AddMkII(t, "Big Boi")
	ost := cl.AddMkII(t, "Tak Øst")
	cl.Join("Tak Øst", "Big Boi")
	c := wiim.NewClient()
	for h, a := range cl.UPnPAddrs() {
		c.SetUPnPAddress(h, a)
	}
	ctx := context.Background()
	if _, err := wiim.Discover(ctx, c, 0, cl.Hosts()); err != nil {
		t.Fatal(err)
	}
	if err := c.SetMute(ctx, boi.Host, true); err != nil {
		t.Fatal(err)
	}
	if !boi.Muted || !ost.Muted {
		t.Errorf("muted: main %v follower %v", boi.Muted, ost.Muted)
	}
	if err := c.SetMute(ctx, boi.Host, false); err != nil {
		t.Fatal(err)
	}
	if boi.Muted || ost.Muted {
		t.Errorf("unmuted: main %v follower %v", boi.Muted, ost.Muted)
	}
}

// A MkII whose UPnP renderer is briefly unreachable is kept, and works
// once UPnP answers again.
func TestMkIIWithoutUPnPAtFirst(t *testing.T) {
	cl := wiimtest.New(t)
	boi := cl.AddMkII(t, "Big Boi")
	c := wiim.NewClient()
	c.SetUPnPAddress(boi.Host, "127.0.0.1:1") // nothing there
	ctx := context.Background()
	sp, err := wiim.Discover(ctx, c, 0, cl.Hosts())
	if err != nil || len(sp) != 1 || sp[0].Profile != wiim.ProfileMkII {
		t.Fatalf("discover: %v %+v", err, sp)
	}
	if _, err := c.Status(ctx, boi.Host); err == nil {
		t.Error("status should fail without UPnP")
	}
	c.SetUPnPAddress(boi.Host, boi.UPnPAddr)
	if st, err := c.Status(ctx, boi.Host); err != nil || st.Volume != 20 {
		t.Errorf("status after UPnP came back: %+v %v", st, err)
	}
}
