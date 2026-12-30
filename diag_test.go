package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseBattery(t *testing.T) {
	// ideviceinfo -q com.apple.mobile.battery from an iPhone 16 Pro held at 80 % by its charge limit.
	held := "BatteryCurrentCapacity: 80\nBatteryIsCharging: false\nExternalChargeCapable: false\n" +
		"ExternalConnected: true\nFullyCharged: false\nGasGaugeCapability: true\nHasBattery: true\n"
	for _, c := range []struct {
		out  string
		want Battery
		str  string
	}{
		{held, Battery{Known: true, Level: 80, OnPower: true}, "80 %, on the charger"},
		{"BatteryCurrentCapacity: 45\nBatteryIsCharging: false\nExternalConnected: false\n", Battery{Known: true, Level: 45}, "45 %, on battery"},
		{"BatteryCurrentCapacity: 60\nBatteryIsCharging: true\nExternalConnected: true\n", Battery{Known: true, Level: 60, OnPower: true, Charging: true}, "60 %, charging"},
		{"", Battery{}, "unknown (device not reachable)"},
		{"ERROR: Could not connect to lockdownd: Invalid HostID (-21)\n", Battery{}, "unknown (device not reachable)"},
	} {
		got := parseBattery(c.out)
		if got != c.want || got.String() != c.str {
			t.Errorf("parseBattery(%q) = %+v %q, want %+v %q", c.out, got, got.String(), c.want, c.str)
		}
	}
}

func TestParseLineGluedError(t *testing.T) {
	// Job 5 on 30-12-2026: stderr landed in the middle of a progress line on the pty.
	var res backupResult
	parseLine("Status     Receiving filesERROR: Could not receive from mobilebackup2 (-4)", &res)
	if res.err != "ERROR: Could not receive from mobilebackup2 (-4)" {
		t.Errorf("err = %q", res.err)
	}
	res = backupResult{}
	if p, pr := parseLine("Backup     [#########.....................]  31%ERROR: Could not receive from mobilebackup2 (-4)", &res); p != PhaseTransfer || pr != 31 || res.err == "" {
		t.Errorf("progress line with error: phase=%q progress=%d err=%q", p, pr, res.err)
	}
	res = backupResult{err: "ErrorCode 105: first"}
	parseLine("ERROR: second", &res)
	if res.err != "ErrorCode 105: first" {
		t.Errorf("first error must stick, got %q", res.err)
	}
}

func TestNetmuxdLine(t *testing.T) {
	level, target, msg := parseNetmuxdLine("[2026-12-30T20:38:00Z INFO  netmuxd::heartbeat] Heartbeat recv failed: Heartbeat(SleepyTime)")
	if level != "INFO" || target != "netmuxd::heartbeat" || msg != "Heartbeat recv failed: Heartbeat(SleepyTime)" {
		t.Errorf("got %q %q %q", level, target, msg)
	}
	if level, _, msg := parseNetmuxdLine("thread 'main' panicked"); level != "" || msg != "thread 'main' panicked" {
		t.Errorf("free text: %q %q", level, msg)
	}
	for msg, want := range map[string]string{
		"Heartbeat recv failed: Heartbeat(SleepyTime)":                                                                  HeartbeatSleep,
		"Heartbeat recv failed: Heartbeat(Timeout)":                                                                     HeartbeatTimeout,
		"Heartbeat send failed: Socket(Os { code: 104, kind: ConnectionReset, message: \"Connection reset by peer\" })": HeartbeatError,
		"Bidirectional stream stopped via heartbeat failure":                                                            "",
		"Client is establishing connection to port 62078":                                                               "",
	} {
		if got := heartbeatReason(msg); got != want {
			t.Errorf("heartbeatReason(%q) = %q, want %q", msg, got, want)
		}
	}
}

func TestHeartbeatNear(t *testing.T) {
	var h heartbeatLog
	t0 := time.Date(2026, 12, 30, 21, 38, 0, 0, time.Local)
	if h.near(t0, 30*time.Second) != nil {
		t.Fatal("empty log")
	}
	h.add(heartbeatEvent{t0.Add(-10 * time.Minute), HeartbeatTimeout})
	h.add(heartbeatEvent{t0.Add(-200 * time.Millisecond), HeartbeatSleep})
	if e := h.near(t0, 30*time.Second); e == nil || e.Reason != HeartbeatSleep {
		t.Errorf("near = %+v", e)
	}
	if e := h.near(t0.Add(-5*time.Minute), 30*time.Second); e != nil {
		t.Errorf("nothing within 30 s of 21:33, got %+v", e)
	}
	if e := h.near(t0.Add(-10*time.Minute-3*time.Second), 30*time.Second); e == nil || e.Reason != HeartbeatTimeout {
		t.Errorf("an event just after the error counts too, got %+v", e)
	}
	for i := 0; i < 40; i++ {
		h.add(heartbeatEvent{t0, HeartbeatError})
	}
	if len(h.events) != 32 {
		t.Errorf("kept %d events", len(h.events))
	}
}

func TestExplainFailure(t *testing.T) {
	lost := "ERROR: Could not receive from mobilebackup2 (-4)"
	onBattery := Battery{Known: true, Level: 45}
	charger := Battery{Known: true, Level: 80, OnPower: true}
	for _, c := range []struct {
		err        string
		hb         *heartbeatEvent
		start, end Battery
		want       string
	}{
		{lost, &heartbeatEvent{Reason: HeartbeatSleep}, Battery{Known: true, Level: 75}, onBattery,
			"Connection to the device was lost: it went to sleep. It was on battery (45 %); keep it on a charger during a backup."},
		{lost, &heartbeatEvent{Reason: HeartbeatTimeout}, charger, charger,
			"Connection to the device was lost: it stopped responding."},
		{lost, nil, onBattery, Battery{}, // unreachable at the end: use the start
			"Connection to the device was lost. It was on battery (45 %); keep it on a charger during a backup."},
		{"ERROR: Could not send to mobilebackup2 (-3)", &heartbeatEvent{Reason: HeartbeatError}, Battery{}, Battery{},
			"Connection to the device was lost."},
		{"timed out", nil, onBattery, onBattery, "timed out"},
		{"ErrorCode 105: Insufficient free disk space", nil, onBattery, onBattery, "ErrorCode 105: Insufficient free disk space"},
	} {
		if got := explainFailure(c.err, c.hb, c.start, c.end); got != c.want {
			t.Errorf("explainFailure(%q, %+v)\n got %q\nwant %q", c.err, c.hb, got, c.want)
		}
	}
}

func TestTimeline(t *testing.T) {
	var nilTL *timeline
	nilTL.add("ignored %d", 1) // no timeline without debug logging
	if nilTL.String() != "" {
		t.Error("nil timeline")
	}
	tl := &timeline{}
	tl.add("battery %s", Battery{Known: true, Level: 45})
	if s := tl.String(); !strings.HasSuffix(s, " battery 45 %, on battery") || len(s) != len("21:38:00 battery 45 %, on battery") {
		t.Errorf("line = %q", s)
	}
	for i := 0; i < timelineMax+10; i++ {
		tl.add("%d %%", i)
	}
	lines := strings.Split(tl.String(), "\n")
	if len(lines) != timelineMax+1 || lines[len(lines)-1] != "… (timeline truncated)" {
		t.Errorf("%d lines, last %q", len(lines), lines[len(lines)-1])
	}
}

func TestRelayLog(t *testing.T) {
	a := &App{muxer: &Muxer{}}
	a.runner = newRunner(a)
	tl := &timeline{}
	a.runner.tl = tl
	in := strings.Join([]string{
		"[2026-12-30T20:30:00Z INFO  netmuxd] Client is establishing connection to port 62078",
		"[2026-12-30T20:38:00Z INFO  netmuxd::heartbeat] Heartbeat recv failed: Heartbeat(SleepyTime)",
		"[2026-12-30T20:38:00Z INFO  netmuxd] Bidirectional stream stopped via heartbeat failure",
		"[2026-12-30T20:38:01Z WARN  netmuxd::heartbeat] Failed to connect to lockdown port",
	}, "\n")
	a.muxer.relayLog(a, strings.NewReader(in))
	if e := a.muxer.heartbeats.near(time.Now(), time.Minute); e == nil || e.Reason != HeartbeatSleep {
		t.Errorf("heartbeat not recorded: %+v", e)
	}
	// Without debug logging only the heartbeat failure and the warning reach the timeline.
	s := tl.String()
	if !strings.Contains(s, "Heartbeat(SleepyTime)") || !strings.Contains(s, "Failed to connect") || strings.Contains(s, "establishing") {
		t.Errorf("timeline without debug:\n%s", s)
	}
	a.debug.Store(true)
	tl2 := &timeline{}
	a.runner.tl = tl2
	a.muxer.relayLog(a, strings.NewReader(in))
	if s := tl2.String(); !strings.Contains(s, "establishing") || !strings.Contains(s, "via heartbeat failure") {
		t.Errorf("timeline with debug:\n%s", s)
	}
}
