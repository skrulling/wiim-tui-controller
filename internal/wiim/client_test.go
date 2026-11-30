package wiim

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnhex(t *testing.T) {
	cases := map[string]string{
		"4368696C646C696B6520576F6E646572": "Childlike Wonder",
		"556E6B6E6F776E":                   "", // "Unknown"
		"not hex":                          "not hex",
		"":                                 "",
	}
	for in, want := range cases {
		if got := unhex(in); got != want {
			t.Errorf("unhex(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSourceName(t *testing.T) {
	cases := map[int]string{31: "Spotify", 41: "Bluetooth", 10: "Network", 99: "Grouped", 77: "Mode 77"}
	for mode, want := range cases {
		if got := SourceName(mode); got != want {
			t.Errorf("SourceName(%d) = %q, want %q", mode, got, want)
		}
	}
}

func TestPlaying(t *testing.T) {
	for state, want := range map[string]bool{"play": true, "loading": true, "pause": false, "stop": false} {
		if got := (Status{State: state}).Playing(); got != want {
			t.Errorf("Playing(%q) = %v", state, got)
		}
	}
}

// fakeSpeaker answers like a WiiM over HTTPS with a self-signed certificate.
func fakeSpeaker(t *testing.T) (host string, got *[]string) {
	var cmds []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cmd := r.URL.Query().Get("command")
		cmds = append(cmds, cmd)
		switch {
		case cmd == "getPlayerStatus":
			w.Write([]byte(`{"type":"0","ch":"0","mode":"31","status":"play","curpos":"1000","totlen":"60000","Title":"4869","vol":"17","mute":"0"}`))
		case cmd == "getStatusEx":
			w.Write([]byte(`{"uuid":"ff98f52b9a4e1fdaf175c372","DeviceName":"Living room","group":"1"}`))
		case cmd == "getMetaInfo":
			w.Write([]byte(`{"metaData":{"title":"Song","artist":"Band","album":"unknow","sampleRate ":"44100"}}`))
		case strings.HasPrefix(cmd, "EQLoad:"):
			w.Write([]byte(`{"status":"OK"}`))
		default:
			w.Write([]byte("OK"))
		}
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "https://"), &cmds
}

func TestClientAgainstFakeSpeaker(t *testing.T) {
	host, cmds := fakeSpeaker(t)
	c := NewClient()
	ctx := context.Background()

	st, err := c.Status(ctx, host)
	if err != nil {
		t.Fatal(err)
	}
	if st.Volume != 17 || st.Mode != 31 || !st.Playing() || st.Title != "Hi" {
		t.Errorf("unexpected status %+v", st)
	}

	info, err := c.DeviceInfo(ctx, host)
	if err != nil {
		t.Fatal(err)
	}
	if info.UUID != "FF98F52B9A4E1FDAF175C372" || !info.IsFollower() {
		t.Errorf("unexpected info %+v", info)
	}

	meta, err := c.MetaInfo(ctx, host)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Title != "Song" || meta.Album != "" || meta.SampleRate != "44100" {
		t.Errorf("unexpected meta %+v", meta)
	}

	if err := c.SetVolume(ctx, host, 150); err != nil {
		t.Fatal(err)
	}
	if err := c.EQLoad(ctx, host, "Bass Booster"); err != nil {
		t.Fatal(err)
	}
	last := (*cmds)[len(*cmds)-2:]
	if last[0] != "setPlayerCmd:vol:100" || last[1] != "EQLoad:Bass Booster" {
		t.Errorf("sent %q", last)
	}
}

// A PNG header that claims 60000×60000 pixels must be refused before decoding.
func TestAlbumArtRejectsHugeImages(t *testing.T) {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 60000)
	binary.BigEndian.PutUint32(ihdr[4:], 60000)
	ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
	var png bytes.Buffer
	png.WriteString("\x89PNG\r\n\x1a\n")
	binary.Write(&png, binary.BigEndian, uint32(len(ihdr)))
	chunk := append([]byte("IHDR"), ihdr...)
	png.Write(chunk)
	binary.Write(&png, binary.BigEndian, crc32.ChecksumIEEE(chunk))

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(png.Bytes())
	}))
	defer srv.Close()
	_, err := NewClient().AlbumArt(context.Background(), srv.URL+"/huge.png")
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("want a too-large error, got %v", err)
	}
}
