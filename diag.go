package main

// Diagnostics for failed backups: the battery state at start and end, heartbeat
// failures reported by netmuxd, and (with debug logging on) a timestamped timeline.

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Battery is what the device reports in the com.apple.mobile.battery domain.
type Battery struct {
	Known    bool
	Level    int  // percent
	OnPower  bool // a charger is connected (a charge limit can stop charging at 80 %)
	Charging bool
}

func parseBattery(out string) Battery {
	kv := parseKeyValues(out)
	level, err := strconv.Atoi(kv["BatteryCurrentCapacity"])
	if err != nil {
		return Battery{}
	}
	return Battery{Known: true, Level: level, OnPower: kv["ExternalConnected"] == "true", Charging: kv["BatteryIsCharging"] == "true"}
}

func (b Battery) String() string {
	switch {
	case !b.Known:
		return "unknown (device not reachable)"
	case b.Charging:
		return fmt.Sprintf("%d %%, charging", b.Level)
	case b.OnPower:
		return fmt.Sprintf("%d %%, on the charger", b.Level)
	default:
		return fmt.Sprintf("%d %%, on battery", b.Level)
	}
}

func readBattery(ctx context.Context, udid string) Battery {
	out, err := runCmd(ctx, 20*time.Second, nil, "ideviceinfo", "-n", "-u", udid, "-q", "com.apple.mobile.battery")
	if err != nil {
		return Battery{}
	}
	return parseBattery(out)
}

// netmuxd logs through env_logger: "[2026-12-30T20:38:00Z INFO  netmuxd::heartbeat] Heartbeat recv failed: Heartbeat(Timeout)".
var (
	netmuxdLineRe = regexp.MustCompile(`^\[\S+\s+(TRACE|DEBUG|INFO|WARN|ERROR)\s+([^\]]*)\]\s?(.*)$`)
	heartbeatRe   = regexp.MustCompile(`Heartbeat (?:recv|send) failed: (.*)`)
)

// parseNetmuxdLine splits a netmuxd log line; lines in another format come back as level "".
func parseNetmuxdLine(line string) (level, target, msg string) {
	g := netmuxdLineRe.FindStringSubmatch(line)
	if g == nil {
		return "", "", line
	}
	return g[1], g[2], g[3]
}

// Why netmuxd gave up on a device. netmuxd then closes every open connection to it,
// which is what ends a running backup with "Could not receive from mobilebackup2".
const (
	HeartbeatSleep   = "sleep"   // the device said it is going to sleep
	HeartbeatTimeout = "timeout" // no heartbeat within the interval the device asked for, plus 5 s
	HeartbeatError   = "error"   // the heartbeat connection itself failed
)

// netmuxd couldn't connect to a device it found, for example "PasswordProtected" when it
// was locked; netmuxd then leaves it out of the device list.
const heartbeatStartFailed = "Failed to start heartbeat service"

func heartbeatReason(msg string) string {
	g := heartbeatRe.FindStringSubmatch(msg)
	switch {
	case g == nil:
		return ""
	case strings.Contains(g[1], "SleepyTime"):
		return HeartbeatSleep
	case strings.Contains(g[1], "Timeout"):
		return HeartbeatTimeout
	default:
		return HeartbeatError
	}
}

type heartbeatEvent struct {
	At     time.Time
	Reason string
}

// heartbeatLog keeps the latest heartbeat failures. netmuxd doesn't say which device
// failed, so a failed backup is matched to one by time.
type heartbeatLog struct {
	mu     sync.Mutex
	events []heartbeatEvent
}

func (h *heartbeatLog) add(e heartbeatEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.events = append(h.events, e); len(h.events) > 32 {
		h.events = h.events[1:]
	}
}

// near returns the latest failure from up to window before t until a few seconds after it.
func (h *heartbeatLog) near(t time.Time, window time.Duration) *heartbeatEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.events) - 1; i >= 0; i-- {
		e := h.events[i]
		if e.At.After(t.Add(5 * time.Second)) {
			continue
		}
		if e.At.Before(t.Add(-window)) {
			break
		}
		return &e
	}
	return nil
}

var connLostRe = regexp.MustCompile(`Could not (?:receive from|send to) mobilebackup2|mobilebackup2 \(-[345]\)`)

// explainFailure turns idevicebackup2's error into a sentence that says what to do about it.
func explainFailure(err string, hb *heartbeatEvent, start, end Battery) string {
	if !connLostRe.MatchString(err) {
		return err
	}
	msg := "Connection to the device was lost"
	if hb != nil {
		switch hb.Reason {
		case HeartbeatSleep:
			msg += ": it went to sleep"
		case HeartbeatTimeout:
			msg += ": it stopped responding"
		}
	}
	msg += "."
	b := end
	if !b.Known {
		b = start
	}
	if b.Known && !b.OnPower {
		msg += fmt.Sprintf(" It was on battery (%d %%); keep it on a charger during a backup.", b.Level)
	}
	return msg
}

// timeline collects timestamped events of one backup when debug logging is on.
type timeline struct {
	mu    sync.Mutex
	lines []string
	full  bool
}

const timelineMax = 3000

func (t *timeline) add(format string, args ...any) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.lines) >= timelineMax {
		if !t.full {
			t.lines = append(t.lines, "… (timeline truncated)")
			t.full = true
		}
		return
	}
	t.lines = append(t.lines, time.Now().Format("15:04:05")+" "+fmt.Sprintf(format, args...))
}

func (t *timeline) String() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(t.lines, "\n")
}
