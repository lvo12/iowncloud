//go:build unix

package main

// End-to-end tests: the real Runner, Watcher and Store drive stand-in versions of
// idevice_id, ideviceinfo and idevicebackup2. The stand-ins are shell scripts on PATH,
// steered through files in $IOC_FAKE: "present" (the device is on the muxer), "charger"
// (it reports a charger), "backup" (how the backup ends: ok, lost or nopasscode) and "hold"
// (the backup stays connected while it exists). A stand-in netmuxd counts its starts in
// "netmuxd-starts", prints "netmuxd-says" to its log on the first start, and makes the device
// appear when it starts again while "appear-on-restart" exists.

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const e2eUDID = "00008030-0011282C0E10C02E"

var e2eTools = map[string]string{
	"idevice_id": `#!/bin/sh
[ -e "$IOC_FAKE/present" ] && echo "00008030-0011282C0E10C02E (Network)"
exit 0
`,
	"ideviceinfo": `#!/bin/sh
[ -e "$IOC_FAKE/present" ] || { echo "ERROR: No device found with udid 00008030-0011282C0E10C02E." >&2; exit 1; }
case "$*" in
  *com.apple.mobile.battery*)
    c=false; [ -e "$IOC_FAKE/charger" ] && c=true
    printf 'BatteryCurrentCapacity: 45\nBatteryIsCharging: %s\nExternalConnected: %s\nHasBattery: true\n' $c $c ;;
  *WillEncrypt*) echo true ;;
  *) printf 'DeviceName: Test-iPad\nProductType: iPad12,2\nProductVersion: 27.2.1\n' ;;
esac
`,
	"netmuxd": `#!/bin/sh
echo x >> "$IOC_FAKE/netmuxd-starts"
n=$(wc -l < "$IOC_FAKE/netmuxd-starts")
[ -e "$IOC_FAKE/appear-on-restart" ] && [ "$n" -ge 2 ] && : > "$IOC_FAKE/present"
[ -e "$IOC_FAKE/netmuxd-says" ] && [ "$n" -eq 1 ] && cat "$IOC_FAKE/netmuxd-says" >&2
exec sleep 600
`,
	// Called as: idevicebackup2 -n -u <udid> backup <dir>
	"idevicebackup2": `#!/bin/sh
while [ -e "$IOC_FAKE/hold" ]; do sleep 0.05; done
echo "Backup directory is \"$5\""
echo 'Started "com.apple.mobilebackup2" service on port 50000.'
echo 'Negotiated Protocol Version 2.1'
echo 'Starting backup...'
case "$(cat "$IOC_FAKE/backup" 2>/dev/null)" in
  lost)
    printf 'Backup     [###...........]  10%%\r'
    printf 'Backup     [####..........]  31%%\r'
    printf 'Status     Receiving filesERROR: Could not receive from mobilebackup2 (-4)\n'
    exit 255 ;;
  nopasscode)
    echo 'Waiting for passcode to be entered on the device'
    echo 'ErrorCode 208: Passcode not entered (MBErrorDomain/208)'
    exit 1 ;;
esac
mkdir -p "$5/$3" && : > "$5/$3/Manifest.db"
for p in 10 50 100; do printf 'Backup     [##########....]  %s%%\r' $p; done
printf '\nReceived 3 files from device.\nBackup Successful.\n'
`,
}

type fakeDevice struct {
	t   *testing.T
	dir string
}

// set turns a stand-in switch on (with a value) or off ("").
func (f fakeDevice) set(name, value string) {
	f.t.Helper()
	p := filepath.Join(f.dir, name)
	if value == "" {
		os.Remove(p)
		return
	}
	if err := os.WriteFile(p, []byte(value), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// newE2E starts an App with a Watcher and a Runner on stand-in tools and short timings.
func newE2E(t *testing.T) (*App, fakeDevice) {
	t.Helper()
	bin, ctl := t.TempDir(), t.TempDir()
	for name, script := range e2eTools {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("IOC_FAKE", ctl)

	saved := []time.Duration{readyWait, readyPoll, batteryRecheck, watchInterval}
	readyWait, readyPoll, batteryRecheck, watchInterval = 10*time.Second, 50*time.Millisecond, 100*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { readyWait, readyPoll, batteryRecheck, watchInterval = saved[0], saved[1], saved[2], saved[3] })

	data := t.TempDir()
	a := &App{
		dataDir:       data,
		backupDir:     t.TempDir(),
		lockdownDir:   filepath.Join(data, "lockdown"),
		muxer:         &Muxer{},
		watcher:       &Watcher{},
		broker:        newBroker(),
		tg:            newTelegram(),
		backupTimeout: time.Minute,
	}
	if free := freeBytes(a.backupDir); free >= 0 && free < minFreeBytes {
		t.Skip("a backup needs 5 GB free in the temp folder")
	}
	if err := os.MkdirAll(a.lockdownDir, 0o700); err != nil {
		t.Fatal(err)
	}
	var err error
	if a.store, err = openStore(filepath.Join(data, "iowncloud.db"), assets); err != nil {
		t.Fatal(err)
	}
	if a.bundle, err = loadBundle(assets); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.EnsureDevice(e2eUDID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a.ctx = ctx
	a.runner = newRunner(a)
	go a.watcher.Run(ctx, a)
	go a.runner.Run(ctx)
	return a, fakeDevice{t, ctl}
}

// waitPhase waits until the running backup of the test device is in the given phase.
func waitPhase(t *testing.T, a *App, phase string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if l := a.runner.Live(e2eUDID); l != nil && l.Phase == phase {
			return
		}
	}
	t.Fatalf("backup never reached phase %q", phase)
}

// waitJob waits until the job is finished and returns it.
func waitJob(t *testing.T, a *App, id int64) *Job {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		j, err := a.store.Job(id)
		if err == nil && j.Status != JobQueued && j.Status != JobRunning {
			return j
		}
	}
	t.Fatalf("job %d did not finish", id)
	return nil
}

func startE2E(t *testing.T, a *App) int64 {
	t.Helper()
	id, err := a.runner.Enqueue(e2eUDID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func wantIn(t *testing.T, what, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Errorf("%s lacks %q:\n%s", what, p, s)
		}
	}
}

func TestE2EBackupOK(t *testing.T) {
	a, dev := newE2E(t)
	dev.set("present", "1")
	j := waitJob(t, a, startE2E(t, a))
	if j.Status != JobOK || j.Files != 3 {
		t.Fatalf("status %q, files %d, error %q", j.Status, j.Files, j.Error)
	}
	wantIn(t, "log", j.Log, "Battery at start: 45 %, on battery", "Backup Successful.", "Battery at end: 45 %, on battery")
	if !fileExists(filepath.Join(a.backupDir, e2eUDID, "Manifest.db")) {
		t.Error("backup folder not written")
	}
}

func TestE2EWaitsForDevice(t *testing.T) {
	a, dev := newE2E(t)
	a.debug.Store(true)
	id := startE2E(t, a)
	waitPhase(t, a, PhaseWaiting)
	dev.set("present", "1") // unlocked: the device shows up on Wi-Fi
	j := waitJob(t, a, id)
	if j.Status != JobOK {
		t.Fatalf("status %q, error %q", j.Status, j.Error)
	}
	wantIn(t, "log", j.Log, "--- timeline (debug logging) ---", "waiting for the device to appear on Wi-Fi", "device ready after")
}

func TestE2EChargerOnly(t *testing.T) {
	a, dev := newE2E(t)
	d, err := a.store.Device(e2eUDID)
	if err != nil {
		t.Fatal(err)
	}
	d.ChargerOnly = true
	if err := a.store.UpdateDeviceSchedule(d); err != nil {
		t.Fatal(err)
	}
	dev.set("present", "1")
	id := startE2E(t, a)
	waitPhase(t, a, PhaseCharger)
	dev.set("charger", "1")
	j := waitJob(t, a, id)
	if j.Status != JobOK {
		t.Fatalf("status %q, error %q", j.Status, j.Error)
	}
	wantIn(t, "log", j.Log, "Battery at start: 45 %, charging")
}

// Switching the charger setting off while a backup waits for a charger starts it on battery.
func TestE2EChargerOnlySwitchedOffWhileWaiting(t *testing.T) {
	a, dev := newE2E(t)
	a.debug.Store(true)
	d, err := a.store.Device(e2eUDID)
	if err != nil {
		t.Fatal(err)
	}
	d.ChargerOnly = true
	if err := a.store.UpdateDeviceSchedule(d); err != nil {
		t.Fatal(err)
	}
	dev.set("present", "1")
	id := startE2E(t, a)
	waitPhase(t, a, PhaseCharger)
	d.ChargerOnly = false
	if err := a.store.UpdateDeviceSchedule(d); err != nil {
		t.Fatal(err)
	}
	j := waitJob(t, a, id)
	if j.Status != JobOK {
		t.Fatalf("status %q, error %q", j.Status, j.Error)
	}
	wantIn(t, "log", j.Log, "Battery at start: 45 %, on battery", "setting changed: back up only on a charger = false")
}

func TestE2EDeviceNeverAppears(t *testing.T) {
	a, _ := newE2E(t)
	readyWait = 500 * time.Millisecond
	j := waitJob(t, a, startE2E(t, a))
	if j.Status != JobFailed {
		t.Fatalf("status %q, want failed", j.Status)
	}
	wantIn(t, "error", j.Error, "didn't show up on Wi-Fi", "Unlock it or put it on a charger")
}

func TestE2EConnectionLost(t *testing.T) {
	a, dev := newE2E(t)
	dev.set("present", "1")
	dev.set("backup", "lost")
	j := waitJob(t, a, startE2E(t, a))
	if j.Status != JobFailed {
		t.Fatalf("status %q, want failed", j.Status)
	}
	wantIn(t, "error", j.Error, "Connection to the device was lost.", "It was on battery (45 %)")
	wantIn(t, "log", j.Log, "--- last output (raw) ---", "Could not receive from mobilebackup2 (-4)")
}

func TestE2ENoPasscode(t *testing.T) {
	a, dev := newE2E(t)
	dev.set("present", "1")
	dev.set("backup", "nopasscode")
	j := waitJob(t, a, startE2E(t, a))
	if j.Status != JobNoPasscode {
		t.Fatalf("status %q (error %q), want %q", j.Status, j.Error, JobNoPasscode)
	}
}

// startMuxer runs the Muxer on the stand-in netmuxd with short search timings.
func startMuxer(t *testing.T, a *App) {
	t.Helper()
	saved := []time.Duration{rescanWait, rescanAgain, rescanDelay, rescanEvery}
	rescanWait, rescanAgain, rescanDelay, rescanEvery = 150*time.Millisecond, time.Second, 100*time.Millisecond, time.Hour
	t.Cleanup(func() { rescanWait, rescanAgain, rescanDelay, rescanEvery = saved[0], saved[1], saved[2], saved[3] })
	go a.muxer.Run(a.ctx, a, a.lockdownDir)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if a.muxer.Status().Running {
			return
		}
	}
	t.Fatal("netmuxd stand-in never started")
}

func netmuxdStarts(dev fakeDevice) int {
	b, _ := os.ReadFile(filepath.Join(dev.dir, "netmuxd-starts"))
	return strings.Count(string(b), "x")
}

// waitStarts waits until the stand-in netmuxd has started n times.
func waitStarts(t *testing.T, dev fakeDevice, n int) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if netmuxdStarts(dev) >= n {
			return
		}
	}
	t.Fatalf("netmuxd started %d times, want %d", netmuxdStarts(dev), n)
}

// A device that netmuxd lost track of shows up once netmuxd looks again: a backup waiting
// for it has netmuxd restart, and the restart doesn't count as a crash.
func TestE2ERescanWhileWaiting(t *testing.T) {
	a, dev := newE2E(t)
	a.debug.Store(true)
	dev.set("appear-on-restart", "1")
	startMuxer(t, a)
	j := waitJob(t, a, startE2E(t, a))
	if j.Status != JobOK {
		t.Fatalf("status %q, error %q", j.Status, j.Error)
	}
	wantIn(t, "log", j.Log, "netmuxd looks for devices again (the backup doesn't see its device)", "device ready after")
	if n := netmuxdStarts(dev); n != 2 {
		t.Errorf("netmuxd started %d times, want 2", n)
	}
	if st := a.muxer.Status(); st.Restarts != 0 || !st.Running {
		t.Errorf("muxer status %+v: a search isn't a crash", st)
	}
}

// After a device dropped off without going to sleep, or couldn't be connected, netmuxd
// looks again by itself; after a device went to sleep it doesn't.
func TestE2ERescanAfterDropOff(t *testing.T) {
	for _, tc := range []struct {
		line   string
		starts int
	}{
		{"[2027-01-01T17:58:07Z INFO  netmuxd::heartbeat] Heartbeat recv failed: Heartbeat(Timeout)", 2},
		{"[2027-01-01T18:05:16Z WARN  netmuxd::heartbeat] Failed to start heartbeat service: PasswordProtected", 2},
		{"[2027-01-01T18:09:01Z INFO  netmuxd::heartbeat] Heartbeat recv failed: Heartbeat(SleepyTime)", 1},
	} {
		t.Run(tc.line[48:], func(t *testing.T) {
			a, dev := newE2E(t)
			dev.set("netmuxd-says", tc.line+"\n")
			startMuxer(t, a)
			if tc.starts > 1 {
				waitStarts(t, dev, tc.starts)
			}
			time.Sleep(400 * time.Millisecond)
			if n := netmuxdStarts(dev); n != tc.starts {
				t.Errorf("netmuxd started %d times, want %d", n, tc.starts)
			}
		})
	}
}

// Search again while a backup is connected waits until the backup is done, so it isn't
// broken off; when nothing runs it happens at once.
func TestE2ERescanWaitsForBackup(t *testing.T) {
	a, dev := newE2E(t)
	dev.set("present", "1")
	dev.set("hold", "1")
	startMuxer(t, a)
	id := startE2E(t, a)
	waitPhase(t, a, PhaseConnecting)
	if a.runner.RequestRescan("test") {
		t.Error("RequestRescan reported now while a backup is connected")
	}
	time.Sleep(300 * time.Millisecond)
	if n := netmuxdStarts(dev); n != 1 {
		t.Fatalf("netmuxd restarted during the backup (%d starts)", n)
	}
	dev.set("hold", "")
	if j := waitJob(t, a, id); j.Status != JobOK {
		t.Fatalf("status %q, error %q", j.Status, j.Error)
	}
	waitStarts(t, dev, 2)
	if !a.runner.RequestRescan("test") {
		t.Error("RequestRescan reported later while nothing runs")
	}
	waitStarts(t, dev, 3)
}

// The Search again button answers with a redirect that says when the search happens.
func TestE2ERescanButton(t *testing.T) {
	a, _ := newE2E(t)
	web, _ := fs.Sub(assets, "web")
	var err error
	if a.pages, err = parsePages(web); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	a.rescan(w, httptest.NewRequest(http.MethodPost, "/devices/rescan", nil))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?rescan=now" {
		t.Fatalf("got %d %q", w.Code, w.Header().Get("Location"))
	}
	w = httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/?rescan=now", nil)
	r.Header.Set("Accept-Language", "en")
	a.devicesPage(w, r)
	wantIn(t, "devices page", w.Body.String(), "Looking for devices again.")
}

// The watcher reads the battery of a device that is online, and the card shows it; an
// offline device shows the last reading.
func TestE2EBatteryOnCard(t *testing.T) {
	a, dev := newE2E(t)
	web, _ := fs.Sub(assets, "web")
	var err error
	if a.pages, err = parsePages(web); err != nil {
		t.Fatal(err)
	}
	dev.set("charger", "1")
	dev.set("present", "1")
	var bat Battery
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && !bat.Known; time.Sleep(20 * time.Millisecond) {
		bat, _ = a.watcher.Battery(e2eUDID)
	}
	if !bat.Known || bat.Level != 45 || !bat.Charging {
		t.Fatalf("battery %+v", bat)
	}
	card := func() string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/devices/"+e2eUDID+"/card", nil)
		r.SetPathValue("udid", e2eUDID)
		r.Header.Set("Accept-Language", "en")
		a.deviceCard(w, r)
		return w.Body.String()
	}
	wantIn(t, "card", card(), "45 %, charging")
	dev.set("present", "")
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && a.watcher.Presence(e2eUDID).Online(); time.Sleep(20 * time.Millisecond) {
	}
	wantIn(t, "offline card", card(), "45 % (just now)")
}
