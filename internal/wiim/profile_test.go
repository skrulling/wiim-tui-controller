package wiim

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestUnreachable(t *testing.T) {
	timeout := &net.OpError{Op: "dial", Err: timeoutErr{}}
	refused := &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}
	for _, c := range []struct {
		err  error
		want bool
	}{
		{context.DeadlineExceeded, true},
		{fmt.Errorf("Get x: %w", context.DeadlineExceeded), true},
		{timeout, true},
		{errors.New("dial tcp 10.0.0.9:443: connect: no route to host"), true},
		{errors.New("dial tcp 10.0.0.9:443: connect: host is down"), true},
		{refused, false},
		{errors.New("remote error: tls: handshake failure"), false},
		{errors.New("getStatusEx: HTTP 404"), false},
	} {
		if got := unreachable(c.err); got != c.want {
			t.Errorf("unreachable(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

// A speaker once identified as basic gets its full API back on a rescan.
func TestRescanRestoresFullAPI(t *testing.T) {
	host, _ := fakeSpeaker(t)
	c := NewClient()
	c.setHost(host, ProfileBasic, &upnpDevice{}, 0)
	if _, err := c.EQList(context.Background(), host); !errors.Is(err, ErrBasicControl) {
		t.Fatalf("setup: %v", err)
	}
	sp, err := Discover(context.Background(), c, 0, []string{host})
	if err != nil || len(sp) != 1 || sp[0].Profile != ProfileWiiM || c.ProfileOf(host) != ProfileWiiM {
		t.Fatalf("after rescan: %v %+v", err, sp)
	}
}

// A speaker that doesn't answer in time isn't probed another way.
func TestSlowSpeakerIsNotDemoted(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var conns atomic.Int32
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			defer conn.Close() // accept, then say nothing
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	sp, _ := Discover(ctx, NewClient(), 0, []string{ln.Addr().String()})
	if len(sp) != 0 {
		t.Errorf("found %+v", sp)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
	if n := conns.Load(); n > 1 {
		t.Errorf("%d connections: it tried again another way", n)
	}
}
