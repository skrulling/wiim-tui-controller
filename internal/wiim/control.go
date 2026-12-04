package wiim

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ---- Grouping ------------------------------------------------------------------
//
// Not in WiiM's official documentation. The syntax is from the WiiM forum and
// older LinkPlay docs; stereo pairs can't be made or restored this way (use
// the WiiM Home app for those).

// JoinGroup makes `host` follow the speaker at `mainIP`. Sent to the joiner.
// The ":wifi0.0.0.0" suffix is what python-linkplay and pywiim send; older
// multiroom firmware (e.g. Audio Pro MkII) needs it.
func (c *Client) JoinGroup(ctx context.Context, host, mainIP string) error {
	_, err := c.Command(ctx, host, "ConnectMasterAp:JoinGroupMaster:eth"+mainIP+":wifi0.0.0.0")
	return err
}

// LeaveGroup makes a follower stand alone again. Sent to the follower.
func (c *Client) LeaveGroup(ctx context.Context, host string) error {
	_, err := c.Command(ctx, host, "ConnectMasterAp:JoinGroupMaster:eth0")
	return err
}

// RemoveFromGroup takes a follower out of the group. Sent to the main speaker.
func (c *Client) RemoveFromGroup(ctx context.Context, mainHost, followerIP string) error {
	return c.expectOK(ctx, mainHost, "multiroom:SlaveKickout:"+followerIP)
}

// Ungroup dissolves the whole group. Sent to the main speaker.
func (c *Client) Ungroup(ctx context.Context, mainHost string) error {
	return c.expectOK(ctx, mainHost, "multiroom:Ungroup")
}

// SetFollowerVolume sets one follower's own volume, via the main speaker.
func (c *Client) SetFollowerVolume(ctx context.Context, mainHost, followerIP string, v int) error {
	if c.upnp(followerIP) != nil {
		return c.SetVolume(ctx, followerIP, v) // its own UPnP volume
	}
	return c.expectOK(ctx, mainHost, fmt.Sprintf("multiroom:SlaveVolume:%s:%d", followerIP, clamp(v, 0, 100)))
}

// SetFollowerMute mutes one follower, via the main speaker.
func (c *Client) SetFollowerMute(ctx context.Context, mainHost, followerIP string, muted bool) error {
	if c.upnp(followerIP) != nil {
		return c.SetMute(ctx, followerIP, muted)
	}
	n := 0
	if muted {
		n = 1
	}
	return c.expectOK(ctx, mainHost, fmt.Sprintf("multiroom:SlaveMute:%s:%d", followerIP, n))
}

// ---- Playback --------------------------------------------------------------------

// Seek jumps to a position in the current track (documented, in seconds).
func (c *Client) Seek(ctx context.Context, host string, pos time.Duration) error {
	if c.upnp(host) != nil {
		return c.upnpCall(ctx, host, "AVTransport", "Seek", "<Unit>REL_TIME</Unit><Target>"+fmtHMS(pos)+"</Target>")
	}
	_, err := c.Command(ctx, host, fmt.Sprintf("setPlayerCmd:seek:%d", int(pos.Seconds())))
	return err
}

// Repeat modes.
const (
	RepeatOff = "off"
	RepeatAll = "all"
	RepeatOne = "one"
)

// PlayMode decodes getPlayerStatus "loop" (documented):
// 0 loop all, 1 single loop, 2 shuffle loop, 3 shuffle no loop, 4 no shuffle no loop.
func PlayMode(loop int) (shuffle bool, repeat string) {
	switch loop {
	case 0:
		return false, RepeatAll
	case 1:
		return false, RepeatOne
	case 2:
		return true, RepeatAll
	case 3:
		return true, RepeatOff
	}
	return false, RepeatOff
}

// SetPlayMode sets shuffle and repeat together with setPlayerCmd:loopmode.
// Documented values: 0 in order no loop, 1 single loop, 2 shuffle loop,
// -1 in order loop. Shuffle without repeat uses 3, matching the status codes.
func (c *Client) SetPlayMode(ctx context.Context, host string, shuffle bool, repeat string) error {
	n := 0
	switch {
	case repeat == RepeatOne:
		n = 1
	case shuffle && repeat == RepeatAll:
		n = 2
	case shuffle:
		n = 3
	case repeat == RepeatAll:
		n = -1
	}
	_, err := c.Command(ctx, host, fmt.Sprintf("setPlayerCmd:loopmode:%d", n))
	return err
}

// ---- Device settings -------------------------------------------------------------

// SleepTimer returns the time until the speaker switches off (0 = none).
func (c *Client) SleepTimer(ctx context.Context, host string) (time.Duration, error) {
	body, err := c.Command(ctx, host, "getShutdown")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(body)))
	if err != nil || n < 0 {
		return 0, nil
	}
	return time.Duration(n) * time.Second, nil
}

// SetSleepTimer switches the speaker off after d; 0 cancels the timer.
func (c *Client) SetSleepTimer(ctx context.Context, host string, d time.Duration) error {
	sec := int(d.Seconds())
	if d <= 0 {
		sec = -1 // documented: -1 cancels
	}
	return c.expectOK(ctx, host, fmt.Sprintf("setShutdown:%d", sec))
}

// Rename sets the speaker's name (shown in apps, AirPlay, Spotify).
// Plain text: older LinkPlay docs say hex, but current WiiM firmware stores
// the argument as given (checked on firmware 5.2).
func (c *Client) Rename(ctx context.Context, host, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, ":?/\\") {
		return fmt.Errorf("names can't be empty or contain : ? / \\")
	}
	return c.expectOK(ctx, host, "setDeviceName:"+name)
}

// Balance is -1 (left) … 0 (centre) … 1 (right). Community-documented.
func (c *Client) Balance(ctx context.Context, host string) (float64, error) {
	body, err := c.Command(ctx, host, "getChannelBalance")
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(strings.TrimSpace(string(body)), 64)
}

func (c *Client) SetBalance(ctx context.Context, host string, b float64) error {
	b = max(-1, min(1, b))
	return c.expectOK(ctx, host, "setChannelBalance:"+strconv.FormatFloat(b, 'f', 1, 64))
}

// SetStatusLight turns the status LED on or off. Community-documented.
func (c *Client) SetStatusLight(ctx context.Context, host string, on bool) error {
	n := 0
	if on {
		n = 1
	}
	return c.expectOK(ctx, host, fmt.Sprintf("LED_SWITCH_SET:%d", n))
}

// Reboot restarts the speaker (documented).
func (c *Client) Reboot(ctx context.Context, host string) error {
	_, err := c.Command(ctx, host, "reboot")
	return err
}
