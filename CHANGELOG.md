# Changelog

Versions of this fork. iowncloud itself was created by Kacper Pruszyński
([plumthedev/iowncloud](https://github.com/plumthedev/iowncloud)).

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
