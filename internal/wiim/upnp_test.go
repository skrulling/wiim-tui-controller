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
		} else if s.Basic {
			t.Errorf("%s marked basic", s.Name)
		}
	}
	if !b.Basic || b.Host != ap.Host || b.Info.UUID != ap.UUID || b.Model() != "LinkPlay speaker" || b.IsFollower() {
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

	// A UPnP error comes back readable.
	if _, err := c.ProbeUPnP(ctx, "127.0.0.1:1", 0); err == nil {
		t.Error("probe of a closed port should fail")
	}
}
