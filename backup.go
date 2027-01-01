package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// Phases of a running backup, shown in the UI and in Telegram.
const (
	PhaseQueued     = "queued"
	PhaseWaiting    = "waiting" // the device isn't on the muxer (yet): asleep, or still waking up
	PhaseCharger    = "charger" // a charger-only device runs on battery
	PhaseSnapshot   = "snapshot"
	PhaseConnecting = "connecting"
	PhasePasscode   = "passcode"
	PhaseTransfer   = "transfer"
)

type Live struct {
	JobID    int64
	UDID     string
	Phase    string
	Progress int
}

// Runner executes backups one at a time.
type Runner struct {
	app   *App
	queue chan int64
	mu    sync.Mutex
	live  map[string]*Live // by UDID
	tl    *timeline        // of the running backup, when debug logging is on

	rescan    chan string // a request to have netmuxd look for devices again
	connected bool        // a backup is talking to its device: netmuxd must not restart
}

func newRunner(app *App) *Runner {
	return &Runner{app: app, queue: make(chan int64, 64), live: map[string]*Live{}, rescan: make(chan string, 1)}
}

// RequestRescan asks for netmuxd to look for devices again (see Muxer.Rescan). That happens
// right away, or as soon as the running backup is done, because a restart would break it
// off. It reports whether it happens right away.
func (r *Runner) RequestRescan(reason string) bool {
	select {
	case r.rescan <- reason:
	default: // one is pending already
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.connected
}

func (r *Runner) setConnected(c bool) {
	r.mu.Lock()
	r.connected = c
	r.mu.Unlock()
}

// note adds an event to the running backup's timeline; it does nothing without one.
func (r *Runner) note(format string, args ...any) {
	r.mu.Lock()
	t := r.tl
	r.mu.Unlock()
	t.add(format, args...)
}

func (r *Runner) Busy(udid string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.live[udid] != nil
}

func (r *Runner) Live(udid string) *Live {
	r.mu.Lock()
	defer r.mu.Unlock()
	if l := r.live[udid]; l != nil {
		c := *l
		return &c
	}
	return nil
}

// update applies f to the device's live state and broadcasts it when f reports a change.
func (r *Runner) update(udid string, f func(*Live) bool) {
	r.mu.Lock()
	l := r.live[udid]
	changed := l != nil && f(l)
	var c Live
	if changed {
		c = *l
	}
	r.mu.Unlock()
	if changed {
		r.app.broker.Publish(LiveEvent{Kind: "job", UDID: udid, JobID: c.JobID, Phase: c.Phase, Progress: c.Progress})
		r.app.tgProgress(c)
	}
}

func setPhase(phase string) func(*Live) bool {
	return func(l *Live) bool {
		changed := l.Phase != phase
		l.Phase = phase
		return changed
	}
}

// Enqueue starts a backup unless one is already queued or running for the device.
func (r *Runner) Enqueue(udid, trigger string) (int64, error) {
	r.mu.Lock()
	if l := r.live[udid]; l != nil {
		r.mu.Unlock()
		return l.JobID, nil
	}
	id, err := r.app.store.CreateJob(udid, trigger)
	if err != nil {
		r.mu.Unlock()
		return 0, err
	}
	r.live[udid] = &Live{JobID: id, UDID: udid, Phase: PhaseQueued}
	r.mu.Unlock()
	r.app.broker.Publish(LiveEvent{Kind: "job", UDID: udid, JobID: id, Phase: PhaseQueued})
	r.queue <- id
	return id, nil
}

func (r *Runner) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case reason := <-r.rescan:
			r.app.muxer.Rescan(reason)
		case id := <-r.queue:
			job, err := r.app.store.Job(id)
			if err != nil {
				log.Printf("job %d: %v", id, err)
				continue
			}
			r.run(ctx, job)
			r.mu.Lock()
			delete(r.live, job.UDID)
			r.mu.Unlock()
			r.app.broker.Publish(LiveEvent{Kind: "job", UDID: job.UDID, JobID: job.ID, Phase: "done", Status: job.Status})
			r.app.jobFinished(job)
		}
	}
}

const minFreeBytes = 5 << 30

func (r *Runner) run(ctx context.Context, job *Job) {
	a := r.app
	d, err := a.store.Device(job.UDID)
	if err != nil {
		job.Status, job.Error = JobFailed, "unknown device"
		a.store.FinishJob(job)
		return
	}
	if free := freeBytes(a.backupDir); free >= 0 && free < minFreeBytes {
		job.Status, job.Error = JobFailed, fmt.Sprintf("only %s free on the backup disk", humanBytes(free))
		a.store.FinishJob(job)
		return
	}

	job.StartedAt = now()
	a.store.StartJob(job.ID, "")
	var tl *timeline
	if a.debug.Load() {
		tl = &timeline{}
		r.mu.Lock()
		r.tl = tl
		r.mu.Unlock()
		defer func() { r.mu.Lock(); r.tl = nil; r.mu.Unlock() }()
	}

	// Don't give up at once: a device that was just unlocked needs a moment to reappear.
	startBat, notReady := r.waitUntilReady(ctx, job.UDID, d.ChargerOnly, tl)
	if notReady != "" {
		lines := []string{notReady}
		if startBat.Known {
			lines = append(lines, "Battery: "+startBat.String())
		}
		if s := tl.String(); s != "" {
			lines = append(lines, "--- timeline (debug logging) ---", s)
		}
		job.Status, job.Error, job.Log = JobFailed, notReady, strings.Join(lines, "\n")
		a.store.FinishJob(job)
		return
	}
	r.setConnected(true)
	defer r.setConnected(false)

	liveDir := filepath.Join(a.backupDir, job.UDID)
	if d.KeepVersions > 0 && a.reflink && fileExists(filepath.Join(liveDir, "Manifest.db")) {
		r.update(job.UDID, setPhase(PhaseSnapshot))
		snap := filepath.Join(a.snapshotDir(job.UDID), job.UDID+"-"+time.Now().Format("20060102-150405"))
		os.MkdirAll(filepath.Dir(snap), 0o755)
		if out, err := exec.Command("cp", "-a", "--reflink=always", liveDir, snap).CombinedOutput(); err != nil {
			log.Printf("snapshot %s: %v %s", snap, err, out)
			os.RemoveAll(snap)
		} else {
			job.Snapshot = snap
		}
	}
	r.update(job.UDID, setPhase(PhaseConnecting))

	// A backup over Wi-Fi tends to break off when the phone runs on battery; say so in the log.
	tl.add("battery %s", startBat)
	res := r.exec(ctx, job.UDID, tl)
	endBat := readBattery(ctx, job.UDID)
	a.watcher.setBattery(job.UDID, endBat)
	tl.add("battery %s", endBat)

	lines := append([]string{"Battery at start: " + startBat.String()}, res.lines...)
	lines = append(lines, "Battery at end: "+endBat.String())
	if s := tl.String(); s != "" {
		lines = append(lines, "--- timeline (debug logging) ---", s)
	}
	if len(res.tail) > 0 {
		lines = append(lines, "--- last output (raw) ---")
		lines = append(lines, res.tail...)
	}
	job.Files, job.Log = res.files, strings.Join(lines, "\n")
	switch {
	case res.ok:
		job.Status = JobOK
		job.Bytes = dirSize(liveDir)
		a.pruneSnapshots(job.UDID, d.KeepVersions)
	case res.errorCode == 208:
		// Nobody typed the passcode; the device sent nothing, so the snapshot is a duplicate.
		job.Status, job.Error = JobNoPasscode, "passcode not entered on the device"
		if job.Snapshot != "" {
			os.RemoveAll(job.Snapshot)
			job.Snapshot = ""
		}
	default:
		var hb *heartbeatEvent
		if !res.errAt.IsZero() {
			hb = a.muxer.heartbeats.near(res.errAt, 30*time.Second)
		}
		job.Status, job.Error = JobFailed, explainFailure(res.err, hb, startBat, endBat)
	}
	a.store.FinishJob(job)
}

// How long a backup waits for its device to appear (and, for a charger-only device, to be
// put on a charger) before it fails, how often it looks, and how often it rereads the
// battery of a charger-only device. Variables, so the end-to-end tests can shorten them.
var (
	readyWait      = 3 * time.Minute
	readyPoll      = 2 * time.Second
	batteryRecheck = 10 * time.Second
)

// A backup that doesn't see its device has netmuxd look again after rescanWait, and again
// every rescanAgain while the device stays away (see Muxer.Rescan). Variables for the tests.
var (
	rescanWait  = 10 * time.Second
	rescanAgain = 45 * time.Second
)

// waitUntilReady waits until the device is on the muxer and, if it backs up only on a
// charger, is on one. It returns the device's battery and, when the wait ran out, why.
// The charger setting is read again on every look, so switching it off in the settings
// lets a backup that is waiting for a charger start at once. No backup is connected while
// it waits, so netmuxd may restart to look for the device again.
func (r *Runner) waitUntilReady(ctx context.Context, udid string, chargerOnly bool, tl *timeline) (Battery, string) {
	start := time.Now()
	var bat Battery
	var batAt time.Time
	noted := ""
	nextRescan := start.Add(rescanWait)
	var settled time.Time // after a restart, until the watcher has asked the new netmuxd
	rescan := func(reason string) {
		if r.app.muxer.Rescan(reason) {
			settled = time.Now().Add(2 * watchInterval)
			tl.add("netmuxd looks for devices again (%s)", reason)
		}
	}
	for {
		if d, err := r.app.store.Device(udid); err == nil && d.ChargerOnly != chargerOnly {
			chargerOnly = d.ChargerOnly
			tl.add("setting changed: back up only on a charger = %v", chargerOnly)
		}
		present := r.app.watcher.Presence(udid).Online() && time.Now().After(settled)
		if present && (batAt.IsZero() || chargerOnly && time.Since(batAt) >= batteryRecheck) {
			bat, batAt = readBattery(ctx, udid), time.Now()
			r.app.watcher.setBattery(udid, bat)
		}
		phase := readiness(present, chargerOnly, bat)
		if phase == "" {
			if noted != "" {
				tl.add("device ready after %s", time.Since(start).Round(time.Second))
			}
			return bat, ""
		}
		if phase != noted {
			noted = phase
			r.update(udid, setPhase(phase))
			if phase == PhaseCharger {
				tl.add("waiting for a charger (battery %s)", bat)
			} else {
				tl.add("waiting for the device to appear on Wi-Fi")
			}
		}
		if !present && time.Now().After(nextRescan) {
			nextRescan = time.Now().Add(rescanAgain)
			rescan("the backup doesn't see its device")
		}
		if time.Since(start) >= readyWait {
			return bat, notReadyError(phase, bat)
		}
		select {
		case <-ctx.Done():
			return bat, "interrupted by restart"
		case reason := <-r.rescan:
			rescan(reason)
		case <-time.After(readyPoll):
		}
	}
}

// readiness returns the phase a backup waits in, or "" when it can start.
// An unknown battery state never blocks: older devices may not report it.
func readiness(present, chargerOnly bool, bat Battery) string {
	switch {
	case !present:
		return PhaseWaiting
	case chargerOnly && bat.Known && !bat.OnPower:
		return PhaseCharger
	}
	return ""
}

func notReadyError(phase string, bat Battery) string {
	if phase == PhaseCharger {
		return fmt.Sprintf("The device wasn't put on a charger within %d minutes (%s). It is set to back up only on a charger.", int(readyWait.Minutes()), bat)
	}
	return fmt.Sprintf("The device didn't show up on Wi-Fi within %d minutes; it is probably asleep. Unlock it or put it on a charger, then try again.", int(readyWait.Minutes()))
}

type backupResult struct {
	ok        bool
	files     int64
	errorCode int
	err       string
	errAt     time.Time // when idevicebackup2 reported err
	lines     []string  // readable log lines
	tail      []string  // last raw output lines, only for a failed backup
}

var (
	ansiRe     = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	overallRe  = regexp.MustCompile(`^Backup\s+\[[^\]]*\]\s+(\d+)%`)
	receivedRe = regexp.MustCompile(`Received (\d+) files from device`)
	errCodeRe  = regexp.MustCompile(`ErrorCode (\d+): ?(.*)`)
	progressRe = regexp.MustCompile(`^Backup\s+\[`)
)

// rawTailLines is how many raw output lines a failed job keeps for diagnosis.
const rawTailLines = 25

// keepLogLine reports whether a line of idevicebackup2 output belongs in the job log.
// Per-file lines and the progress bar are noise; result lines such as
// "Backup Successful." and "Backup Failed." must stay.
func keepLogLine(line string) bool {
	for _, p := range []string{"Receiving", "Sending", "[", "Status"} {
		if strings.HasPrefix(line, p) {
			return false
		}
	}
	return !progressRe.MatchString(line)
}

// parseLine interprets one line of idevicebackup2 output; it updates res and returns
// the phase and overall progress it implies (empty phase / -1 when unchanged).
func parseLine(line string, res *backupResult) (phase string, progress int) {
	progress = -1
	switch {
	case strings.Contains(line, "Waiting for passcode"):
		phase = PhasePasscode
	case overallRe.MatchString(line):
		p, _ := strconv.Atoi(overallRe.FindStringSubmatch(line)[1])
		phase, progress = PhaseTransfer, p
	case receivedRe.MatchString(line):
		res.files, _ = strconv.ParseInt(receivedRe.FindStringSubmatch(line)[1], 10, 64)
	case strings.Contains(line, "Backup Successful"):
		res.ok = true
	case errCodeRe.MatchString(line):
		g := errCodeRe.FindStringSubmatch(line)
		res.errorCode, _ = strconv.Atoi(g[1])
		res.err = strings.TrimSpace(line)
	case strings.Contains(line, "No device found"):
		if res.err == "" {
			res.err = strings.TrimSpace(line)
		}
	}
	// Errors go to stderr and can land in the middle of a progress line on the pty,
	// e.g. "Status     Receiving filesERROR: Could not receive from mobilebackup2 (-4)".
	if e := errorPart(line); e != "" && res.err == "" {
		res.err = e
	}
	return phase, progress
}

// errorPart returns the "ERROR: …" part of a line, or "".
func errorPart(line string) string {
	if i := strings.Index(line, "ERROR:"); i >= 0 {
		return strings.TrimSpace(line[i:])
	}
	return ""
}

// How often the debug timeline samples the file being received and the battery.
const (
	fileSampleEvery    = time.Minute
	batterySampleEvery = 5 * time.Minute
)

// exec runs idevicebackup2 under a pty (it buffers progress output otherwise).
// With a timeline it also records phases, progress, file and battery samples and errors.
func (r *Runner) exec(ctx context.Context, udid string, tl *timeline) backupResult {
	timeout := r.app.backupTimeout
	if timeout <= 0 {
		timeout = defaultBackupTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "idevicebackup2", "-n", "-u", udid, "backup", r.app.backupDir)
	f, err := pty.Start(cmd)
	if err != nil {
		return backupResult{err: err.Error(), errAt: time.Now()}
	}
	defer f.Close()

	if tl != nil {
		done := make(chan struct{})
		defer close(done)
		go func() {
			t := time.NewTicker(batterySampleEvery)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
					tl.add("battery %s", readBattery(ctx, udid))
				}
			}
		}()
	}

	var res backupResult
	var logLines []string
	var tail []string // last raw lines, progress included
	var notedPhase, file, bar string
	notedProgress := -1
	var sampled time.Time
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	sc.Split(scanLinesCR)
	for sc.Scan() {
		line := strings.TrimSpace(ansiRe.ReplaceAllString(sc.Text(), ""))
		if line == "" {
			continue
		}
		if tail = append(tail, line); len(tail) > rawTailLines {
			tail = tail[1:]
		}
		hadErr := res.err != ""
		phase, progress := parseLine(line, &res)
		if !hadErr && res.err != "" {
			res.errAt = time.Now()
			tl.add("idevicebackup2: %s", res.err)
		}
		if phase != "" {
			r.update(udid, func(l *Live) bool {
				changed := l.Phase != phase || (progress >= 0 && progress != l.Progress)
				l.Phase = phase
				if progress >= 0 {
					l.Progress = progress
				}
				return changed
			})
			if phase != notedPhase {
				notedPhase = phase
				tl.add("phase %s", phase)
			}
			if progress >= 0 && progress != notedProgress {
				notedProgress = progress
				tl.add("%d %%", progress)
			}
		}
		if tl != nil {
			switch {
			case strings.HasPrefix(line, "Receiving") || strings.HasPrefix(line, "Sending"):
				file = line
			case strings.HasPrefix(line, "["):
				bar = line
			}
			if file != "" && time.Since(sampled) >= fileSampleEvery {
				sampled = time.Now()
				tl.add("%s %s", file, bar)
			}
		}
		// Keep the log readable: skip per-file and progress-bar noise, but not an error glued to it.
		keep := line
		if !keepLogLine(line) {
			keep = errorPart(line)
		}
		if keep != "" && len(logLines) < 400 {
			if n := len(logLines); n == 0 || logLines[n-1] != keep {
				logLines = append(logLines, keep)
			}
		}
	}
	waitErr := cmd.Wait()
	if waitErr != nil {
		tl.add("idevicebackup2 exited: %v", waitErr)
	} else {
		tl.add("idevicebackup2 exited")
	}
	if !res.ok && len(tail) > 0 {
		log.Printf("backup %s failed (%v, %v); last output:\n%s", udid, waitErr, ctx.Err(), strings.Join(tail, "\n"))
		res.tail = tail
	}
	res.lines = logLines
	if !res.ok && res.err == "" {
		res.errAt = time.Now()
		res.err = "idevicebackup2 failed"
		if waitErr != nil {
			res.err = waitErr.Error()
		}
		if ctx.Err() != nil {
			res.err = "timed out"
		}
	}
	return res
}

// scanLinesCR splits on \n and \r so progress redraws become separate lines.
func scanLinesCR(data []byte, atEOF bool) (int, []byte, error) {
	for i, b := range data {
		if b == '\n' || b == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// Snapshots

func (a *App) snapshotDir(udid string) string {
	return filepath.Join(a.backupDir, ".snapshots", udid)
}

type Version struct {
	Path string
	Time time.Time
	Live bool
}

// Versions lists restorable copies of a device, newest first.
func (a *App) Versions(d *Device) []Version {
	var out []Version
	live := filepath.Join(a.backupDir, d.UDID)
	if d.LastOK > 0 && fileExists(filepath.Join(live, "Manifest.db")) {
		out = append(out, Version{live, time.Unix(d.LastOK, 0), true})
	}
	entries, _ := os.ReadDir(a.snapshotDir(d.UDID))
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() > entries[j].Name() })
	for _, e := range entries {
		ts := strings.TrimPrefix(e.Name(), d.UDID+"-")
		t, err := time.ParseInLocation("20060102-150405", ts, time.Local)
		if err != nil || !e.IsDir() {
			continue
		}
		out = append(out, Version{filepath.Join(a.snapshotDir(d.UDID), e.Name()), t, false})
	}
	return out
}

func (a *App) pruneSnapshots(udid string, keep int) {
	entries, _ := os.ReadDir(a.snapshotDir(udid))
	var names []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), udid+"-") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for i, n := range names {
		if i >= keep {
			os.RemoveAll(filepath.Join(a.snapshotDir(udid), n))
		}
	}
}

// checkReflink reports whether dir supports copy-on-write copies (Btrfs, XFS).
func checkReflink(dir string) bool {
	src := filepath.Join(dir, ".reflink-test")
	dst := src + ".copy"
	defer os.Remove(src)
	defer os.Remove(dst)
	if err := os.WriteFile(src, []byte("iowncloud"), 0o600); err != nil {
		return false
	}
	return exec.Command("cp", "--reflink=always", src, dst).Run() == nil
}

func freeBytes(dir string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

func dirSize(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := d.Info(); err == nil && !d.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// enableEncryption turns on backup encryption with a user-chosen password.
// The password only lives in the child's environment; it is never stored.
func (a *App) enableEncryption(udid, password string) error {
	out, _ := runCmd(context.Background(), 3*time.Minute, []string{"BACKUP_PASSWORD=" + password},
		"idevicebackup2", "-n", "-u", udid, "encryption", "on")
	if !strings.Contains(out, "enabled successfully") && !strings.Contains(out, "already enabled") {
		return errors.New(strings.TrimSpace(ansiRe.ReplaceAllString(out, "")))
	}
	return a.refreshDeviceInfo(udid)
}
