# Installation

The [quick start](../README.md#quick-start) in the README gets one container running, and
[Requirements](../README.md#requirements) says what the network and the disk need. This page has the
rest: image tags, checking an image, building it yourself, several networks and Synology.

## Images

Images are built for amd64 and arm64 and published to
[GitHub Container Registry](https://github.com/lvo12/iowncloud/pkgs/container/iowncloud):

| Tag | What |
|---|---|
| `latest` | the newest release |
| `X.Y.Z`, e.g. `0.5.0` | a specific release |
| `X.Y`, e.g. `0.5` | the newest patch of a release line |
| `edge` | the current `master`, not released yet |

Every image has an SBOM and a signed build provenance attestation. To check that an image was built
by this repository's CI:

```bash
gh attestation verify oci://ghcr.io/lvo12/iowncloud:latest --owner lvo12
```

To build it yourself: `docker build -t iowncloud .`, then use `image: iowncloud`.

## Several networks

One container serves one layer-2 network. To back up devices in several networks, for example the
home LAN and a separate VLAN for the kids or guests, run one container per network, each with its
own address, data folder, backup folder and password. A macvlan network per VLAN works well:

```yaml
services:
  iowncloud-home:
    image: ghcr.io/lvo12/iowncloud:latest
    restart: unless-stopped
    networks:
      home: { ipv4_address: 192.168.1.50 }
    volumes:
      - ./data-home:/data
      - /volume1/iphone-backups/home:/backups
  iowncloud-kids:
    image: ghcr.io/lvo12/iowncloud:latest
    restart: unless-stopped
    networks:
      kids: { ipv4_address: 192.168.50.50 }
    volumes:
      - ./data-kids:/data
      - /volume1/iphone-backups/kids:/backups

networks:
  home:
    driver: macvlan
    driver_opts: { parent: eth0 }
    ipam: { config: [{ subnet: 192.168.1.0/24, gateway: 192.168.1.1 }] }
  kids:
    driver: macvlan
    driver_opts: { parent: eth0.50 }
    ipam: { config: [{ subnet: 192.168.50.0/24, gateway: 192.168.50.1 }] }
```

With macvlan the Docker host itself can't reach its containers directly (a Linux limitation);
other machines in the network can.

## Synology

1. In DSM, create a shared folder (e.g. `iphone-backups`) on a Btrfs volume.
2. In Container Manager, create a project from the compose file in the [quick start](../README.md#quick-start).
3. For USB pairing, plug the iPhone or iPad into a USB port on the NAS.
