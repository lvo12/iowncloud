# Security

## Reporting a vulnerability

Please don't open a public issue. Report it privately through GitHub instead:
**Security** tab → **Report a vulnerability**
(<https://github.com/lvo12/iowncloud/security/advisories/new>). You will get an answer as soon as
possible, and the fix and the advisory are published together.

Only the latest release gets fixes.

## What is sensitive

- **`/data`** holds the database and the **pairing records**. A pairing record lets whoever has it
  talk to the iPhone or iPad as a trusted computer. Keep `/data` private, and encrypt any copy of
  it.
- **Backups** are encrypted with the backup password set on the device. iowncloud never stores
  that password, so without it a backup cannot be read or restored.
- **The web app** has its own login. Expose it only on your home network or over a VPN.
  `IOWNCLOUD_AUTH=off` belongs only behind a reverse proxy that does the authentication.
- **One-time links** in notifications can start a backup of one device, and nothing else. Each
  link works once and expires after 12 hours. A backup still needs the passcode on the device.

## What leaves your network

- Notifications go to the channels you configure.
- Once a day, iowncloud asks GitHub for the latest release of this repository, to show whether an
  update exists. Set `IOWNCLOUD_UPDATE_REPO=off` to turn that off.

Nothing else: no telemetry, no account, no cloud.
