<p align="center"><img src="web/static/icon-512.png" width="96" height="96" alt=""></p>

<h1 align="center">iOwnCloud</h1>

<p align="center">Back up your iPhone or iPad to your own NAS instead of iCloud.</p>

<p align="center">
  <a href="https://github.com/lvo12/iowncloud/actions/workflows/ci.yml"><img src="https://github.com/lvo12/iowncloud/actions/workflows/ci.yml/badge.svg?branch=master" alt="CI"></a>
  <a href="https://github.com/lvo12/iowncloud/releases/latest"><img src="https://img.shields.io/github/v/release/lvo12/iowncloud" alt="Latest release"></a>
  <a href="https://github.com/lvo12/iowncloud/pkgs/container/iowncloud"><img src="https://img.shields.io/badge/image-ghcr.io%2Flvo12%2Fiowncloud-blue" alt="Container image"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/lvo12/iowncloud" alt="License: AGPL-3.0"></a>
</p>

<p align="center"><img src="docs/images/hero.png" width="860" alt="iowncloud on a phone: the device list with a backup at 62 %, a device page, and the passcode prompt in dark mode"></p>

> **This is a fork of [plumthedev/iowncloud](https://github.com/plumthedev/iowncloud) by Kacper
> Pruszyński.** He designed and built iowncloud: the backup runner around libimobiledevice and
> netmuxd, the web app, the reminders and notifications, and the one-tap ntfy and Telegram
> buttons. Many thanks to him for making it and for sharing it as open source. This fork adds a
> configurable backup timeout, clearer job logs, a progress percentage, iPad wording, eleven
> more languages, a version check and more documentation; see [CHANGELOG.md](CHANGELOG.md).

iowncloud is a single Docker container with a phone-friendly web app. It makes the same full,
encrypted backups as Finder or iTunes, over Wi-Fi, and keeps previous versions on your disk.
When a backup is due it sends you a reminder (ntfy, Telegram, or any of ~30 services) with a
**Back up now** button. Tap it, type your iPhone passcode, done.

> **Why a button and not a fully automatic nightly backup?** Since recent iOS versions, every
> encrypted backup to a computer must be confirmed with the passcode on the phone. Apple doesn't
> let anyone skip that (iCloud excepted). iowncloud makes that one tap as painless as possible.

<p align="center"><img src="docs/images/backup-flow.gif" width="420" alt="A device card going from Back up now, via connecting and the passcode prompt, through the progress percentage to Last backup just now"></p>

<p align="center"><sub>One backup from start to finish: connecting, the passcode prompt on the phone, progress, done.
Screenshots use made-up demo devices.</sub></p>

## Features

- Full encrypted backups over Wi-Fi in Finder/iTunes format, restorable with Apple's tools
- Previous versions via copy-on-write snapshots (Btrfs/XFS), so a failed backup never eats the last good one
- Reminders when a backup is due and the phone is home, with a one-tap start button:
  - **ntfy**: native action button, nothing opens
  - **Telegram**: inline button; the message updates with live progress
  - **anything else shoutrrr supports**: a one-time link
- Pair once over USB (plugged into the NAS) or by uploading the pairing file from a Mac/PC
- Live progress and battery level in the web app; installable on the home screen
- 13 languages, see [Languages](#languages)
- No cloud, no account, no telemetry

| Activity | Alerts | After tapping the button | Dark mode |
|---|---|---|---|
| <img src="docs/images/activity-light.png" width="200" alt="Activity: recent backups of all devices"> | <img src="docs/images/notifications-light.png" width="200" alt="Alerts: an ntfy and a Telegram channel"> | <img src="docs/images/action-light.png" width="200" alt="Enter your passcode, after tapping Back up now in a notification"> | <img src="docs/images/devices-dark.png" width="200" alt="The device list in dark mode"> |

## Quick start

```bash
docker compose up -d
```

with this `docker-compose.yml` (adjust the backup path):

```yaml
services:
  iowncloud:
    image: ghcr.io/lvo12/iowncloud:latest
    restart: unless-stopped
    network_mode: host          # required: mDNS discovery
    privileged: true            # optional: USB pairing
    volumes:
      - /dev/bus/usb:/dev/bus/usb
      - ./data:/data
      - /volume1/iphone-backups:/backups
    environment:
      TZ: Europe/Amsterdam
```

Open `http://<nas-ip>:8080`, choose a password and add your iPhone or iPad.

Images are built for amd64 and arm64 and published to
[GitHub Container Registry](https://github.com/lvo12/iowncloud/pkgs/container/iowncloud).
[Installation](docs/installation.md) lists the image tags and explains how to check an image, build
it yourself, run one container per network, and set it up on a Synology NAS.

### Requirements

- **Same layer-2 network.** Devices announce themselves with mDNS, multicast on the local link,
  which routers, VLAN boundaries and Docker's bridge network don't pass. The container must be in
  the same layer-2 network (subnet/VLAN) as the devices: use `network_mode: host`, or give the
  container its own address in that network with a macvlan or ipvlan network. For the buttons in
  notifications the phone only has to reach the server, so VPN works for those.
- **Btrfs or XFS** for the backup folder if you want previous versions. On ext4 you get one copy per device.
- amd64 or arm64.

One container serves one layer-2 network. To back up devices in several networks, run one container
per network; see [Several networks](docs/installation.md#several-networks).

## Adding an iPhone or iPad

The iPhone must trust the server once:

- **USB:** plug it into the NAS, open *Add iPhone or iPad*, tap *Pair*, then *Trust* on the phone.
- **Pairing file:** on a Mac, tick *Show this iPhone when on Wi-Fi* in Finder, then upload
  `/var/db/lockdown/<UDID>.plist`. On Windows the files are in `C:\ProgramData\Apple\Lockdown\`.

Then turn on **backup encryption** on the device page. You pick the password; iowncloud
never stores it. Without encryption, Health data, saved passwords and Wi-Fi settings are skipped.

**The first backup is a full one** and can take many hours over Wi-Fi. It only stands a chance
when the iPhone or iPad stays on the charger, on Wi-Fi, until it's done. On battery the device
goes to sleep, netmuxd drops it and the backup breaks off, and a full backup that breaks off
starts again from the beginning. Turn on *Only on a charger* for the device, so iowncloud waits
for the charger.

A device that doesn't show as online although it's awake and unlocked: tap **Search again** on
the Devices page.

To get a pairing file on Windows, or when a device on Wi-Fi never shows as online, see
[Pairing](docs/pairing.md).

## Notifications

Add a channel under *Alerts*. Forms are generated for every
[shoutrrr](https://github.com/nicholas-fedor/shoutrrr) service, or paste a shoutrrr URL.

- **ntfy** (recommended for iPhone): self-host ntfy or use ntfy.sh. Self-hosted servers need
  `upstream-base-url: https://ntfy.sh` for instant iOS delivery (only a message ID leaves your network).
- **Telegram**: create a bot with @BotFather and use it **only for iowncloud**. iowncloud
  long-polls the bot for button taps, so the NAS needs no public address.
- **Home Assistant**: receive everything through a webhook and start backups from automations,
  see [Home Assistant](docs/home-assistant.md).

Buttons call the *server address* set in *Settings*, so the phone must reach it.

## Home Assistant

iowncloud has no Home Assistant integration of its own, but its notifications and one-time
links are enough for automations. [Home Assistant](docs/home-assistant.md) has a worked example that
starts the backup when the iPhone goes on the charger at night.

## Restoring

Backups are plain Finder/iTunes backup folders. Copy one from the NAS into
`~/Library/Application Support/MobileSync/Backup/` (Mac) or
`%APPDATA%\Apple Computer\MobileSync\Backup\` (Windows), connect the iPhone and choose
*Restore Backup*. The app's *How to restore* page has the details.

## Configuration

| Variable | Default | |
|---|---|---|
| `IOWNCLOUD_LISTEN` | `:8080` | HTTP address. The image's health check (`iowncloud healthcheck`) calls `/healthz` on this port |
| `IOWNCLOUD_DATA` | `/data` | Database and pairing records (**sensitive**: a pairing record grants full access to the phone) |
| `IOWNCLOUD_BACKUPS` | `/backups` | Backup folder |
| `IOWNCLOUD_PASSWORD` | | Sets the admin password on first start |
| `IOWNCLOUD_AUTH` | `on` | `off` disables the login, only behind an authenticating proxy |
| `IOWNCLOUD_MUXER` | `on` | `off` doesn't start netmuxd (development) |
| `IOWNCLOUD_UPDATE_REPO` | `lvo12/iowncloud` | GitHub repository whose latest release is checked once a day to show whether a newer version exists; `off` disables the check |
| `IOWNCLOUD_BACKUP_TIMEOUT` | `6h` | Maximum duration of one backup (Go duration, e.g. `12h`). The first full backup of a large device over Wi-Fi can take longer than 6 hours |
| `TZ` | UTC | Time zone for reminder windows |

## How it works

A Go daemon supervises [netmuxd](https://github.com/jkcoxson/netmuxd), which finds iPhones or iPads over
USB and mDNS, and runs [libimobiledevice](https://libimobiledevice.org)'s `idevicebackup2`.
Before each backup the previous one is snapshotted with `cp --reflink`. State lives in SQLite.
The UI is server-rendered Go templates with htmx and Pico CSS, with no Node build step.

Each container runs **one backup at a time**. Backups that are due or started while another one
runs wait in a queue and follow one after the other. Restarting the container marks queued and
running jobs as interrupted. Containers are independent, so several containers back up in
parallel. A first full backup of a large device can take many hours and holds up the queue in the
meantime; see `IOWNCLOUD_BACKUP_TIMEOUT`.

Once a device has dropped off without going to sleep (a Wi-Fi hiccup, an access point
restarting), or was locked when netmuxd tried to connect, netmuxd doesn't look for it again
until it announces itself, which a device that stays awake doesn't do. iowncloud then restarts
netmuxd so it looks again: while a backup waits for its device, a minute after such a drop-off
(at most every 10 minutes), and when you tap *Search again*. Never while a backup is connected:
a restart closes every connection.

## Languages

English, Deutsch, Español, Français, Italiano, Nederlands, Polski, Português (Brasil), Türkçe,
Русский, 日本語, 한국어 and 简体中文.

The app follows the language of the browser or phone, and the language can also be picked under
Settings. A browser language that isn't available falls back to English, never to a related
language. Notifications have their own language setting, also under Settings. Keep it on English
if automations match on notification titles.

The German, Spanish, French, Italian, Portuguese, Turkish, Russian, Japanese, Korean and Chinese
texts were translated with Claude and have not been checked by native speakers yet. Corrections
are welcome: each language is one file in [`locales/`](locales).
To add a language, see [Translations](CONTRIBUTING.md#translations).

## Contributing

Bug reports, translation fixes and pull requests are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md).
It also explains how to build, run and test iowncloud.
Questions go to [Discussions](https://github.com/lvo12/iowncloud/discussions/categories/q-a).
Report security problems privately, as described in [SECURITY.md](SECURITY.md).
Everyone who takes part follows the [code of conduct](CODE_OF_CONDUCT.md).

## License

AGPL-3.0. libimobiledevice (LGPL-2.1) and netmuxd (LGPL-2.1) are run as separate programs;
their sources are linked from the [Dockerfile](Dockerfile) at the exact versions used.
