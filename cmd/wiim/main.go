// Command wiim controls WiiM speakers on the local network.
// Run it without arguments for the interactive TUI.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/skrulling/wiim-tui-controller/internal/tui"
	"github.com/skrulling/wiim-tui-controller/internal/wiim"
)

// Set by GoReleaser.
var version = "dev"

const usage = `wiim – control WiiM speakers on your network

Usage:
  wiim                     open the interactive controller
  wiim list                list speakers
  wiim status              show what's playing and the volume
  wiim vol                 show the volume
  wiim vol 30|+5|-5        set or change the volume
  wiim mute | unmute
  wiim play | pause | toggle | next | prev
  wiim seek 1:30|+10|-10   jump to a position, or forward/back in seconds
  wiim shuffle on|off
  wiim repeat off|all|one
  wiim input [NAME]        list inputs, or switch (wifi, bluetooth, line-in, optical, udisk)
  wiim eq [NAME|off]       list EQ presets, or set one
  wiim preset [N]          list presets, or play preset N

Groups:
  wiim groups              show groups
  wiim join MAIN           make the speaker (-s) play what MAIN plays
  wiim leave               take the speaker (-s) out of its group
  wiim ungroup             split the group the speaker (-s) is in

Speaker settings:
  wiim sleep [MIN|off]     show or set the sleep timer
  wiim rename NAME
  wiim balance [-1..1]     show or set left/right balance
  wiim light on|off        status light
  wiim reboot
  wiim version

Options:
  -s, --speaker NAME       speaker to control (part of its name); default: the first main speaker
      --host IP[,IP]       speaker address(es); skips the network scan
      --json               JSON output for list and status
      --scan SECONDS       how long to scan the network (default 1.5)

Environment: WIIM_SPEAKER, WIIM_HOST work like --speaker and --host.
`

type options struct {
	speaker string
	hosts   []string
	json    bool
	scan    time.Duration
	args    []string
}

func parseArgs(argv []string) (options, error) {
	o := options{
		speaker: os.Getenv("WIIM_SPEAKER"),
		scan:    1500 * time.Millisecond,
	}
	if h := os.Getenv("WIIM_HOST"); h != "" {
		o.hosts = strings.Split(h, ",")
	}
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		next := func() (string, error) {
			if i+1 >= len(argv) {
				return "", fmt.Errorf("%s needs a value", a)
			}
			i++
			return argv[i], nil
		}
		switch {
		case a == "-s" || a == "--speaker":
			v, err := next()
			if err != nil {
				return o, err
			}
			o.speaker = v
		case strings.HasPrefix(a, "--speaker="):
			o.speaker = strings.TrimPrefix(a, "--speaker=")
		case a == "--host":
			v, err := next()
			if err != nil {
				return o, err
			}
			o.hosts = strings.Split(v, ",")
		case strings.HasPrefix(a, "--host="):
			o.hosts = strings.Split(strings.TrimPrefix(a, "--host="), ",")
		case a == "--json":
			o.json = true
		case a == "--scan":
			v, err := next()
			if err != nil {
				return o, err
			}
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return o, fmt.Errorf("--scan: %v", err)
			}
			o.scan = time.Duration(f * float64(time.Second))
		case a == "-h" || a == "--help" || a == "help":
			fmt.Print(usage)
			os.Exit(0)
		case a == "-v" || a == "--version":
			o.args = append(o.args, "version")
		case strings.HasPrefix(a, "-") && !isNumberArg(a):
			return o, fmt.Errorf("unknown option %s", a)
		default:
			o.args = append(o.args, a)
		}
	}
	return o, nil
}

// "-5" is a volume change, not an option.
func isNumberArg(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}

func main() {
	o, err := parseArgs(os.Args[1:])
	if err != nil {
		fail(err)
	}
	if len(o.args) > 0 && o.args[0] == "version" {
		fmt.Println("wiim", version)
		return
	}

	c := wiim.NewClient()

	if len(o.args) == 0 {
		if err := tui.Run(c, tui.Options{Hosts: o.hosts, Speaker: o.speaker, Scan: o.scan, Version: version}); err != nil {
			fail(err)
		}
		return
	}

	if err := runCommand(c, o); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "wiim:", err)
	os.Exit(1)
}

// findSpeakers uses --host, else the cached addresses, else a network scan.
func findSpeakers(ctx context.Context, c *wiim.Client, o options) ([]wiim.Speaker, error) {
	if len(o.hosts) > 0 {
		return wiim.Discover(ctx, c, 0, o.hosts)
	}
	if cached := wiim.LoadCachedHosts(); len(cached) > 0 {
		sp, _ := wiim.Discover(ctx, c, 0, cached)
		if len(sp) == len(cached) && (o.speaker == "" || pick(sp, o.speaker) != nil) {
			return sp, nil
		}
	}
	sp, err := wiim.Discover(ctx, c, o.scan, nil)
	if err == nil {
		wiim.SaveCachedHosts(sp)
	}
	return sp, err
}

func pick(sp []wiim.Speaker, name string) *wiim.Speaker {
	name = strings.ToLower(name)
	for i := range sp {
		if strings.ToLower(sp[i].Name) == name {
			return &sp[i]
		}
	}
	for i := range sp {
		if strings.Contains(strings.ToLower(sp[i].Name), name) {
			return &sp[i]
		}
	}
	return nil
}

// target picks the speaker to act on, and the main speaker of its group
// (playback commands go to the main speaker).
func target(sp []wiim.Speaker, name string) (speaker, leader *wiim.Speaker, err error) {
	if len(sp) == 0 {
		return nil, nil, errors.New("no WiiM speakers found (try --host IP)")
	}
	if name != "" {
		speaker = pick(sp, name)
		if speaker == nil {
			return nil, nil, fmt.Errorf("no speaker matching %q", name)
		}
	} else {
		for i := range sp {
			if !sp[i].IsFollower() {
				speaker = &sp[i]
				break
			}
		}
		if speaker == nil {
			speaker = &sp[0]
		}
	}
	leader = speaker
	if speaker.IsFollower() {
		for i := range sp {
			for _, f := range sp[i].Followers {
				if f.UUID == speaker.Info.UUID {
					leader = &sp[i]
				}
			}
		}
	}
	return speaker, leader, nil
}

func runCommand(c *wiim.Client, o options) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	sp, err := findSpeakers(ctx, c, o)
	if err != nil {
		return err
	}
	cmd, args := o.args[0], o.args[1:]

	if cmd == "list" {
		return printList(ctx, c, sp, o.json)
	}

	s, leader, err := target(sp, o.speaker)
	if err != nil {
		return err
	}

	switch cmd {
	case "status":
		return printStatus(ctx, c, s, leader, o.json)

	case "vol", "volume":
		st, err := c.Status(ctx, s.Host)
		if err != nil {
			return err
		}
		if len(args) == 0 {
			fmt.Println(st.Volume)
			return nil
		}
		v, err := strconv.Atoi(args[0])
		if err != nil {
			return fmt.Errorf("volume must be a number, +N or -N")
		}
		if strings.HasPrefix(args[0], "+") || strings.HasPrefix(args[0], "-") {
			v += st.Volume
		}
		v = max(0, min(100, v))
		if err := c.SetVolume(ctx, s.Host, v); err != nil {
			return err
		}
		fmt.Printf("%s: %d\n", s.Name, v)
		return nil

	case "mute", "unmute":
		return c.SetMute(ctx, s.Host, cmd == "mute")

	case "play":
		return c.Play(ctx, leader.Host)
	case "pause":
		return c.Pause(ctx, leader.Host)
	case "toggle":
		return c.TogglePlay(ctx, leader.Host)
	case "next":
		return c.Next(ctx, leader.Host)
	case "prev", "previous":
		return c.Prev(ctx, leader.Host)

	case "seek":
		if len(args) == 0 {
			return errors.New("usage: wiim seek 1:30 | +10 | -10")
		}
		st, err := c.Status(ctx, leader.Host)
		if err != nil {
			return err
		}
		pos, err := parsePosition(args[0], st.Position)
		if err != nil {
			return err
		}
		return c.Seek(ctx, leader.Host, pos)

	case "shuffle", "repeat":
		st, err := c.Status(ctx, leader.Host)
		if err != nil {
			return err
		}
		shuffle, repeat := wiim.PlayMode(st.Loop)
		if len(args) == 0 {
			if cmd == "shuffle" {
				fmt.Println(onOff(shuffle))
			} else {
				fmt.Println(repeat)
			}
			return nil
		}
		v := strings.ToLower(args[0])
		if cmd == "shuffle" {
			if v != "on" && v != "off" {
				return errors.New("usage: wiim shuffle on|off")
			}
			shuffle = v == "on"
		} else {
			if v != wiim.RepeatOff && v != wiim.RepeatAll && v != wiim.RepeatOne {
				return errors.New("usage: wiim repeat off|all|one")
			}
			repeat = v
		}
		return c.SetPlayMode(ctx, leader.Host, shuffle, repeat)

	case "groups", "group":
		return printGroups(sp)

	case "join":
		if len(args) == 0 {
			return errors.New("usage: wiim -s SPEAKER join MAIN")
		}
		main := pick(sp, strings.Join(args, " "))
		if main == nil {
			return fmt.Errorf("no speaker matching %q", strings.Join(args, " "))
		}
		if main.Host == s.Host {
			return errors.New("a speaker can't join itself; pick it with -s and name another speaker")
		}
		if err := c.JoinGroup(ctx, s.Host, main.Host); err != nil {
			return err
		}
		fmt.Printf("%s joined %s\n", s.Name, main.Name)
		return nil

	case "leave":
		if !s.IsFollower() || leader.Host == s.Host {
			return fmt.Errorf("%s isn't following another speaker", s.Name)
		}
		return c.RemoveFromGroup(ctx, leader.Host, s.Host)

	case "ungroup":
		if len(leader.Followers) == 0 {
			return fmt.Errorf("%s isn't in a group", s.Name)
		}
		return c.Ungroup(ctx, leader.Host)

	case "sleep":
		if len(args) == 0 {
			d, err := c.SleepTimer(ctx, s.Host)
			if err != nil {
				return err
			}
			if d == 0 {
				fmt.Println("off")
			} else {
				fmt.Println(d.Round(time.Minute))
			}
			return nil
		}
		if strings.EqualFold(args[0], "off") {
			return c.SetSleepTimer(ctx, s.Host, 0)
		}
		min, err := strconv.Atoi(args[0])
		if err != nil || min <= 0 {
			return errors.New("usage: wiim sleep MINUTES|off")
		}
		return c.SetSleepTimer(ctx, s.Host, time.Duration(min)*time.Minute)

	case "rename":
		if len(args) == 0 {
			return errors.New("usage: wiim -s SPEAKER rename NEW NAME")
		}
		return c.Rename(ctx, s.Host, strings.Join(args, " "))

	case "balance":
		if len(args) == 0 {
			b, err := c.Balance(ctx, s.Host)
			if err != nil {
				return err
			}
			fmt.Println(b)
			return nil
		}
		b, err := strconv.ParseFloat(args[0], 64)
		if err != nil || b < -1 || b > 1 {
			return errors.New("balance is a number from -1 (left) to 1 (right)")
		}
		return c.SetBalance(ctx, s.Host, b)

	case "light":
		if len(args) == 0 || (args[0] != "on" && args[0] != "off") {
			return errors.New("usage: wiim light on|off")
		}
		return c.SetStatusLight(ctx, s.Host, args[0] == "on")

	case "reboot", "restart":
		return c.Reboot(ctx, s.Host)

	case "input":
		if len(args) == 0 {
			for _, in := range wiim.Inputs {
				fmt.Printf("%-10s %s\n", in.Mode, in.Name)
			}
			return nil
		}
		return c.SwitchInput(ctx, leader.Host, args[0])

	case "eq":
		if len(args) == 0 {
			list, err := c.EQList(ctx, leader.Host)
			if err != nil {
				return err
			}
			fmt.Println(strings.Join(list, "\n"))
			return nil
		}
		if strings.EqualFold(args[0], "off") {
			return c.EQOff(ctx, leader.Host)
		}
		return c.EQLoad(ctx, leader.Host, strings.Join(args, " "))

	case "preset":
		if len(args) == 0 {
			list, err := c.Presets(ctx, leader.Host)
			if err != nil {
				return err
			}
			if len(list) == 0 {
				fmt.Println("No presets set up (add them in the WiiM Home app).")
			}
			for _, p := range list {
				fmt.Printf("%2d  %s  (%s)\n", p.Number, p.Name, p.Source)
			}
			return nil
		}
		n, err := strconv.Atoi(args[0])
		if err != nil {
			return fmt.Errorf("preset must be a number")
		}
		return c.PlayPreset(ctx, leader.Host, n)
	}

	return fmt.Errorf("unknown command %q (see wiim --help)", cmd)
}

func printList(ctx context.Context, c *wiim.Client, sp []wiim.Speaker, asJSON bool) error {
	type row struct {
		Name     string `json:"name"`
		Host     string `json:"host"`
		Model    string `json:"model"`
		Role     string `json:"role"`
		Volume   int    `json:"volume"`
		Muted    bool   `json:"muted"`
		State    string `json:"state"`
		Firmware string `json:"firmware"`
		Profile  string `json:"profile"` // wiim, linkplay-4443 or basic (UPnP only)
	}
	var rows []row
	for _, s := range sp {
		st, _ := c.Status(ctx, s.Host)
		role, state := "main", st.State
		if s.IsFollower() {
			// A follower plays whatever its main speaker plays.
			role, state = "follower", "grouped"
		}
		rows = append(rows, row{s.Name, s.Host, s.Model(), role, st.Volume, st.Muted, state, s.Info.Firmware, s.Profile.String()})
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(rows)
	}
	if len(rows) == 0 {
		fmt.Println("No speakers found.")
	}
	for _, r := range rows {
		indent := ""
		if r.Role == "follower" {
			indent = "  └ "
		}
		mute := ""
		if r.Muted {
			mute = " (muted)"
		}
		basic := ""
		if r.Profile == wiim.ProfileBasic.String() {
			basic = "  (basic control)"
		}
		fmt.Printf("%-28s %-15s vol %3d%s  %s%s\n", indent+r.Name, r.Host, r.Volume, mute, r.State, basic)
	}
	return nil
}

func printGroups(sp []wiim.Speaker) error {
	found := false
	for _, s := range sp {
		if s.IsFollower() || len(s.Followers) == 0 {
			continue
		}
		found = true
		kind := "group"
		if s.Group.IsStereoPair() {
			kind = "stereo pair"
		}
		var names []string
		for _, f := range s.Followers {
			names = append(names, f.Name)
		}
		fmt.Printf("%s (%s): %s + %s\n", s.Name, kind, s.Name, strings.Join(names, ", "))
	}
	if !found {
		fmt.Println("No groups. Every speaker plays on its own.")
	}
	return nil
}

// parsePosition reads "1:30", "90", "+10" or "-10" (seconds).
func parsePosition(arg string, current time.Duration) (time.Duration, error) {
	bad := errors.New("position is m:ss, seconds, or +N / -N seconds")
	if strings.HasPrefix(arg, "+") || strings.HasPrefix(arg, "-") {
		n, err := strconv.Atoi(arg)
		if err != nil {
			return 0, bad
		}
		return max(0, current+time.Duration(n)*time.Second), nil
	}
	var secs int
	for _, part := range strings.Split(arg, ":") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return 0, bad
		}
		secs = secs*60 + n
	}
	return time.Duration(secs) * time.Second, nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func printStatus(ctx context.Context, c *wiim.Client, s, leader *wiim.Speaker, asJSON bool) error {
	st, err := c.Status(ctx, s.Host)
	if err != nil {
		return err
	}
	lst := st
	if leader != s {
		lst, _ = c.Status(ctx, leader.Host)
	}
	meta, err := c.MetaInfo(ctx, leader.Host)
	if err != nil || meta.Title == "" {
		meta = wiim.MetaInfo{Title: lst.Title, Artist: lst.Artist, Album: lst.Album}
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(map[string]any{
			"speaker": s.Name, "host": s.Host, "volume": st.Volume, "muted": st.Muted,
			"state": lst.State, "source": wiim.SourceName(lst.Mode),
			"title": meta.Title, "artist": meta.Artist, "album": meta.Album,
			"position_ms": lst.Position.Milliseconds(), "duration_ms": lst.Duration.Milliseconds(),
		})
	}
	fmt.Printf("%s  ·  %s  ·  %s\n", s.Name, wiim.SourceName(lst.Mode), lst.State)
	if meta.Title != "" {
		fmt.Printf("%s — %s\n", meta.Title, meta.Artist)
	}
	mute := ""
	if st.Muted {
		mute = " (muted)"
	}
	fmt.Printf("Volume %d%s\n", st.Volume, mute)
	return nil
}
