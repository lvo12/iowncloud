package main

import (
	"bufio"
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Muxer supervises netmuxd, which serves the usbmuxd protocol for USB and Wi-Fi devices.
type Muxer struct {
	mu       sync.Mutex
	running  bool
	restarts int
	lastErr  string
	since    time.Time
	notified time.Time

	stop       context.CancelFunc // ends the running netmuxd; nil while none runs
	rescanning bool               // the running netmuxd is being restarted on purpose
	lastRescan time.Time
	rescanDue  bool // an automatic search is planned

	heartbeats heartbeatLog
}

type MuxerStatus struct {
	Enabled  bool
	Running  bool
	Restarts int
	LastErr  string
	Since    time.Time
}

func (m *Muxer) Status() MuxerStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return MuxerStatus{true, m.running, m.restarts, m.lastErr, m.since}
}

// Run keeps netmuxd alive until ctx ends, restarting it with backoff.
func (m *Muxer) Run(ctx context.Context, app *App, lockdownDir string) {
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		pctx, stop := context.WithCancel(ctx)
		cmd := exec.CommandContext(pctx, "netmuxd", "--plist-storage", lockdownDir)
		// Info level for netmuxd's own messages: that is where heartbeat failures show up.
		cmd.Env = append(os.Environ(), "RUST_LOG=warn,netmuxd=info")
		out, _ := cmd.StderrPipe() // stdout only carries a device-list dump on every client request
		start := time.Now()
		err := cmd.Start()
		if err == nil {
			m.mu.Lock()
			m.stop = stop
			m.mu.Unlock()
			m.set(true, "")
			go m.relayLog(app, out)
			err = cmd.Wait()
		}
		m.mu.Lock()
		m.stop = nil
		onPurpose := m.rescanning
		m.rescanning = false
		m.mu.Unlock()
		stop()
		if ctx.Err() != nil {
			return
		}
		if onPurpose {
			continue // restarted to look for devices again: not a crash, start at once
		}
		msg := "exited"
		if err != nil {
			msg = err.Error()
		}
		m.mu.Lock()
		m.restarts++
		m.mu.Unlock()
		m.set(false, msg)
		log.Printf("netmuxd %s, restarting in %s", msg, backoff)
		if time.Since(start) > time.Minute {
			backoff = 2 * time.Second
		}
		if time.Since(m.notified) > time.Hour { // a crash loop must not spam
			m.notified = time.Now()
			app.notify(Event{Kind: EvMuxer, Detail: msg})
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, time.Minute)
	}
}

// Rescan restarts netmuxd so it looks for devices again. Once a device has dropped off
// without going to sleep (a Wi-Fi hiccup, an access point restarting) or was locked when
// netmuxd tried to connect, netmuxd doesn't look for it again: it waits for the device to
// announce itself, which a device that stays awake doesn't do. So an awake, unlocked iPad
// can stay offline for an hour. A restart closes every connection to every device, so only
// the Runner calls this, never while a backup is connected. It reports whether netmuxd was
// restarted.
func (m *Muxer) Rescan(reason string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stop == nil || m.rescanning {
		return false
	}
	m.rescanning = true
	m.lastRescan = time.Now()
	m.stop()
	log.Printf("netmuxd: looking for devices again (%s)", reason)
	return true
}

// How long after a device dropped off netmuxd looks again by itself, and how often at most.
// Variables, so the tests can shorten them.
var (
	rescanDelay = time.Minute
	rescanEvery = 10 * time.Minute
)

// planRescan has netmuxd look for devices again a little later, so a device that dropped
// off shows up again once it's back. The Runner holds it back while a backup is connected.
func (m *Muxer) planRescan(app *App, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rescanDue {
		return
	}
	m.rescanDue = true
	wait := max(rescanDelay, time.Until(m.lastRescan.Add(rescanEvery)))
	time.AfterFunc(wait, func() {
		m.mu.Lock()
		m.rescanDue = false
		m.mu.Unlock()
		app.runner.RequestRescan(reason)
	})
}

func (m *Muxer) set(running bool, errMsg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.running = running
	m.since = time.Now()
	if errMsg != "" {
		m.lastErr = errMsg
	}
}

// relayLog passes netmuxd's log on. Heartbeat failures are always logged and remembered,
// so a backup that breaks off can be explained; other info lines only with debug logging.
func (m *Muxer) relayLog(app *App, r io.Reader) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		level, target, msg := parseNetmuxdLine(line)
		if reason := heartbeatReason(msg); reason != "" {
			m.heartbeats.add(heartbeatEvent{At: time.Now(), Reason: reason})
			log.Printf("[netmuxd] a device dropped off (heartbeat %s): %s", reason, msg)
			app.runner.note("netmuxd: %s", msg)
			if reason != HeartbeatSleep { // a device that went to sleep announces itself when it wakes
				m.planRescan(app, "a device dropped off: heartbeat "+reason)
			}
			continue
		}
		if strings.HasPrefix(msg, heartbeatStartFailed) {
			// "PasswordProtected": the device was locked. Unlocked, it doesn't announce itself again.
			m.planRescan(app, "a device couldn't be connected: "+msg)
		}
		switch level {
		case "INFO", "DEBUG", "TRACE":
			if app.debug.Load() {
				log.Printf("[netmuxd] %s: %s", target, msg)
				app.runner.note("netmuxd: %s", msg)
			}
		default:
			log.Printf("[netmuxd] %s", line)
			app.runner.note("netmuxd: %s", line)
		}
	}
}

// Presence of a device as reported by the muxer.
type Presence struct {
	USB bool
	Net bool
}

func (p Presence) Online() bool { return p.USB || p.Net }

// Watcher polls the muxer for connected devices and keeps device info and battery fresh.
type Watcher struct {
	mu         sync.Mutex
	present    map[string]Presence
	refreshing map[string]bool
	attempted  map[string]time.Time // last info refresh attempt; only touched by the poll loop
	battery    map[string]batteryReading
	reading    map[string]bool      // battery being read
	batTried   map[string]time.Time // last battery read attempt; only touched by the poll loop
}

// batteryReading is the last battery state a device reported, and when.
type batteryReading struct {
	Battery
	At time.Time
}

// batteryEvery is how often the watcher reads the battery of a device that is online and
// has no backup queued or running (the backup reads it itself); a variable for the tests.
var batteryEvery = 3 * time.Minute

// Battery returns the last battery state the device reported, and when; zero if never.
func (w *Watcher) Battery(udid string) (Battery, time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.battery[udid]
	return r.Battery, r.At
}

// setBattery remembers a battery reading and reports whether it differs from the last one.
func (w *Watcher) setBattery(udid string, b Battery) bool {
	if !b.Known {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.battery == nil {
		w.battery = map[string]batteryReading{}
	}
	old := w.battery[udid]
	w.battery[udid] = batteryReading{b, time.Now()}
	return old.Battery != b
}

// readBatteryOf reads the battery in the background and redraws the cards when it changed.
func (w *Watcher) readBatteryOf(app *App, udid string) {
	w.mu.Lock()
	if w.reading[udid] {
		w.mu.Unlock()
		return
	}
	w.reading[udid] = true
	w.mu.Unlock()
	go func() {
		defer func() { w.mu.Lock(); delete(w.reading, udid); w.mu.Unlock() }()
		if w.setBattery(udid, readBattery(app.ctx, udid)) {
			app.broker.Publish(LiveEvent{Kind: "presence"})
		}
	}()
}

var idLine = regexp.MustCompile(`^([0-9A-Fa-f-]{20,})\s+\((USB|Network)\)`)

func parseDeviceList(out string) map[string]Presence {
	m := map[string]Presence{}
	for _, line := range strings.Split(out, "\n") {
		g := idLine.FindStringSubmatch(strings.TrimSpace(line))
		if g == nil {
			continue
		}
		p := m[g[1]]
		if g[2] == "USB" {
			p.USB = true
		} else {
			p.Net = true
		}
		m[g[1]] = p
	}
	return m
}

func (w *Watcher) Presence(udid string) Presence {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.present[udid]
}

// UnpairedUSB lists devices plugged in over USB that have no pairing record yet.
func (w *Watcher) UnpairedUSB(lockdownDir string) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for udid, p := range w.present {
		if p.USB && !fileExists(filepath.Join(lockdownDir, udid+".plist")) {
			out = append(out, udid)
		}
	}
	return out
}

// watchInterval is how often the watcher asks the muxer which devices are there; a variable for tests.
var watchInterval = 5 * time.Second

func (w *Watcher) Run(ctx context.Context, app *App) {
	w.present = map[string]Presence{}
	w.refreshing = map[string]bool{}
	w.attempted = map[string]time.Time{}
	w.reading = map[string]bool{}
	w.batTried = map[string]time.Time{}
	tick := time.NewTicker(watchInterval)
	defer tick.Stop()
	for {
		w.poll(ctx, app)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (w *Watcher) poll(ctx context.Context, app *App) {
	for _, udid := range pairedUDIDs(app.lockdownDir) {
		if isNew, _ := app.store.EnsureDevice(udid); isNew {
			log.Printf("registered paired device %s", udid)
		}
	}
	out, _ := runCmd(ctx, 15*time.Second, nil, "idevice_id")
	present := parseDeviceList(out)
	w.mu.Lock()
	changed := len(present) != len(w.present)
	for k, v := range present {
		if w.present[k] != v {
			changed = true
		}
	}
	w.present = present
	w.mu.Unlock()
	if changed {
		app.broker.Publish(LiveEvent{Kind: "presence"})
	}

	for udid, p := range present {
		if !p.Online() {
			continue
		}
		d, err := app.store.Device(udid)
		if err != nil {
			continue // not paired with us
		}
		app.store.TouchDevice(udid)
		if time.Since(time.Unix(d.InfoAt, 0)) > time.Hour && time.Since(w.attempted[udid]) > 10*time.Minute && !app.runner.Busy(udid) {
			w.attempted[udid] = time.Now()
			w.refreshInfo(app, udid)
		}
		if time.Since(w.batTried[udid]) >= batteryEvery && !app.runner.Busy(udid) {
			w.batTried[udid] = time.Now()
			w.readBatteryOf(app, udid)
		}
	}
}

func (w *Watcher) refreshInfo(app *App, udid string) {
	w.mu.Lock()
	if w.refreshing[udid] {
		w.mu.Unlock()
		return
	}
	w.refreshing[udid] = true
	w.mu.Unlock()
	go func() {
		defer func() { w.mu.Lock(); delete(w.refreshing, udid); w.mu.Unlock() }()
		if err := app.refreshDeviceInfo(udid); err != nil {
			log.Printf("device info %s: %v", udid, err)
		}
	}()
}

// refreshDeviceInfo reads name, model, iOS version and backup encryption from the device.
func (a *App) refreshDeviceInfo(udid string) error {
	out, err := runCmd(context.Background(), 30*time.Second, nil, "ideviceinfo", "-n", "-u", udid)
	if err != nil {
		return err
	}
	info := parseKeyValues(out)
	enc := -1
	if v, err := runCmd(context.Background(), 30*time.Second, nil, "ideviceinfo", "-n", "-u", udid, "-q", "com.apple.mobile.backup", "-k", "WillEncrypt"); err == nil {
		switch strings.TrimSpace(v) {
		case "true":
			enc = 1
		case "false", "":
			enc = 0
		}
	}
	err = a.store.UpdateDeviceInfo(udid, info["DeviceName"], info["ProductType"], info["ProductVersion"], enc)
	a.broker.Publish(LiveEvent{Kind: "presence"})
	return err
}

func parseKeyValues(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(line, ": "); ok && !strings.HasPrefix(k, " ") {
			m[k] = strings.TrimSpace(v)
		}
	}
	return m
}

func pairedUDIDs(dir string) []string {
	files, _ := filepath.Glob(filepath.Join(dir, "*.plist"))
	var out []string
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".plist")
		if validUDID(name) {
			out = append(out, name)
		}
	}
	return out
}

var udidRe = regexp.MustCompile(`^[0-9A-Fa-f]{8}-?[0-9A-Fa-f]{16}$|^[0-9A-Fa-f]{40}$`)

func validUDID(s string) bool { return udidRe.MatchString(s) }

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// runCmd runs a tool with a timeout and returns combined output.
func runCmd(ctx context.Context, timeout time.Duration, env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Pairing over USB.

type PairResult struct {
	State string // "trust" (tap Trust on the phone), "ok", "error"
	Out   string
}

// pairUSB runs one pairing attempt; the first attempt usually asks to tap Trust on the phone.
func (a *App) pairUSB(udid string) PairResult {
	out, _ := runCmd(context.Background(), 60*time.Second, nil, "idevicepair", "-u", udid, "pair")
	switch {
	case strings.Contains(out, "SUCCESS"):
	case strings.Contains(out, "trust dialog") || strings.Contains(out, "passcode"):
		return PairResult{"trust", out}
	default:
		return PairResult{"error", out}
	}
	if wout, err := runCmd(context.Background(), 30*time.Second, nil, "idevicewifi", "-u", udid, "on"); err != nil {
		return PairResult{"error", out + "\n" + wout}
	}
	os.Chmod(filepath.Join(a.lockdownDir, udid+".plist"), 0o600)
	a.store.EnsureDevice(udid)
	go a.refreshDeviceInfo(udid)
	return PairResult{"ok", out}
}

func usbAvailable() bool {
	entries, err := os.ReadDir("/dev/bus/usb")
	return err == nil && len(entries) > 0
}
