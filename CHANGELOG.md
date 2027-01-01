# Changelog

Versions of this fork. iowncloud itself was created by Kacper Pruszyński
([plumthedev/iowncloud](https://github.com/plumthedev/iowncloud)).

## v0.6.0 (2027-01-01)

- New: **Search again** on the Devices page. Once a device had dropped off without going to
  sleep (a Wi-Fi hiccup, an access point restarting), or was locked when netmuxd tried to
  connect, netmuxd didn't look for it again until the device announced itself, so an awake,
  unlocked iPad could stay offline for an hour. The button restarts netmuxd so it looks again.
  iowncloud also does this by itself: while a backup waits for its device (after 10 seconds, then
  every 45), and a minute after such a drop-off (at most every 10 minutes). Never while a backup
  is connected; a request then waits until the backup is done.
- New: the device cards show the battery, such as *86 %, charging*. iowncloud reads it every
  3 minutes while the device is online; a device that is offline shows the last reading and how
  long ago it was. Below 20 % on battery the chip turns orange.
- Fixed: switching off *Only on a charger* didn't help a backup that was already waiting
  for a charger; it kept waiting until the device was put on one. The backup now reads the setting
  again while it waits and starts at once.
- Security: the session and language cookies are `HttpOnly`, and `Secure` when iowncloud is
  reached over HTTPS, directly or through a reverse proxy that sends `X-Forwarded-Proto: https`.
  Over plain HTTP on the home network they can't be `Secure`, or the browser would not send them
  back. Found by CodeQL code scanning.
- Updated: shoutrrr v0.29.0, go-i18n v2.7.0 and modernc.org/sqlite v1.64.0. Renovate keeps the
  dependencies up to date with a weekly pull request for minor and patch updates, merged only when
  every check passes.
- The image stays on netmuxd v0.4.3. The x86_64 build of netmuxd v0.4.4 dies at start on CPUs
  without AVX, such as the Intel Celeron J4125 found in many NAS units, so no device would be found.
  The image build now refuses a netmuxd that doesn't start on such a CPU.
- Docs: the first full backup only succeeds when the device stays on the charger and on Wi-Fi
  until it's done. The README is shorter; installation, pairing and Home Assistant moved to
  [docs/](docs/README.md).
- CI builds the image for every pull request too.

## v0.5.0 (2026-12-31)

- Security: `golang.org/x/net` v0.65.0 fixes
  [GO-2026-7051](https://pkg.go.dev/vuln/GO-2026-7051) (excessive CPU use in IDNA processing),
  which sending a notification could reach. `golang.org/x/crypto` v0.62.0 and `golang.org/x/text`
  v0.45.0 are updated too.
- Docker health check: `iowncloud healthcheck` calls `/healthz`, so `docker ps`, Synology Container
  Manager and Portainer show whether iowncloud is healthy.
- Every image has an SBOM and a signed build provenance attestation. Check an image with
  `gh attestation verify oci://ghcr.io/lvo12/iowncloud:0.5.0 --owner lvo12`.
- CI checks formatting, runs the tests with the race detector, runs staticcheck and govulncheck,
  and scans the published image with Trivy. Actions are pinned to commit SHAs.
- End-to-end tests run a whole backup against stand-in tools: a device that shows up late, a
  charger-only device, a lost connection and a passcode that isn't entered.
- Releases are made by CI from a pushed tag, with the changelog section as the notes.
- A code of conduct, a pull request template, and questions in GitHub Discussions.
- The Go module path is `github.com/lvo12/iowncloud`.

## v0.4.0 (2026-12-31)

- A backup waits up to 3 minutes for its device instead of failing at once with "No device found".
  Over Wi-Fi an iPhone or iPad on battery dozes off; the card asks to unlock it or put it on a
  charger.
- New per-device option "Only on a charger": the backup waits until the device is on a charger.
  A phone held at a charge limit (for example 80 %) counts as on the charger.
- A broken-off backup explains itself, for example "Connection to the device was lost: it went to
  sleep. It was on battery (45 %); keep it on a charger during a backup." An error printed in the
  middle of a progress line is no longer missed.
- The battery level and charger state are logged at the start and end of every backup.
- Debug logging (Settings → Diagnostics, off by default) adds a timeline to each backup's log and
  shows netmuxd's messages in the container log.
- Masked channel secrets in the notification settings show as dots instead of `%E2%80%A2`.
- Ready-made images for amd64 and arm64: `ghcr.io/lvo12/iowncloud` with the tags `latest`,
  `0.4.0`, `0.4` and `edge`.
- README: screenshots, a demo GIF, badges, and a Home Assistant example that starts a backup when
  the phone goes on the charger. New CONTRIBUTING.md, SECURITY.md and issue forms.
- Database migration 002 (the charger option) runs by itself at start.

## v0.3.0 (2026-12-30)

- Ten more languages: German, Spanish, French, Italian, Portuguese (Brazil), Turkish, Russian,
  Japanese, Korean and Simplified Chinese, translated with Claude. Corrections by native speakers
  are welcome.
- A browser language that isn't available now falls back to English instead of a related language
  (for example Russian for Ukrainian).
- Tests check every language for missing plural forms and placeholders.

## v0.2.0 (2026-12-30)

- Job log keeps "Backup Successful." and "Backup Failed."; a failed job shows the last 25 raw lines
  of idevicebackup2 output.
- `IOWNCLOUD_BACKUP_TIMEOUT` (default 6h): the first full backup of a large device over Wi-Fi can
  take longer than 6 hours.
- The device card shows the transfer percentage; static files are versioned so browsers pick up
  new ones right after an upgrade.
- Texts say "iPhone or iPad"; common iPad, iPad mini and iPad Air models get their names.
- Dutch translation.
- The version and whether a newer release exists are shown at the bottom of every page
  (`IOWNCLOUD_UPDATE_REPO`, `off` disables the check).
- README: pairing from Windows with pymobiledevice3, devices that never come online, layer-2
  requirement, one container per network, one backup at a time per container.

## v0.1.0

The original iowncloud by Kacper Pruszyński (upstream commit 5020f30, "feat: iowncloud MVP").
