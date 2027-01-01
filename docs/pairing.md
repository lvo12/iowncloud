# Pairing

The README explains how a device trusts the server: over USB, or with a pairing file from a Mac or PC
(see [Adding an iPhone or iPad](../README.md#adding-an-iphone-or-ipad)). This page covers getting
that pairing file on Windows, and a device on Wi-Fi that never shows as online.

## Pairing file from Windows with Python

The Apple Devices app (or iTunes) doesn't always keep *Show this iPhone when on Wi-Fi*
ticked. [pymobiledevice3](https://github.com/doronz88/pymobiledevice3) turns it on reliably:

1. Install Apple Devices (or iTunes) for the USB driver, and Python 3 from python.org.
2. In PowerShell, using the Windows Python (not Cygwin or MSYS), run
   `py -m pip install pymobiledevice3`.
3. Connect the device with a cable that carries data (some USB-C cables only charge) and unlock it.
4. `py -m pymobiledevice3 usbmux list` should show the device and its UDID.
5. `py -m pymobiledevice3 lockdown wifi-connections on`. If the device doesn't trust this PC
   yet, tap *Trust* and enter the passcode on it, then run the command again.
6. Upload `C:\ProgramData\Apple\Lockdown\<UDID>.plist` as the pairing file. The folder is hidden
   and needs administrator rights, so copy the file out first.

Trusting the PC again creates a new pairing: upload the new file, the old one stops working.

## A device on Wi-Fi never shows as online

Since iOS 26.4, netmuxd recognises a device by an `authTag` in its Bonjour announcement, derived
from the pairing record. A device that no longer trusts this server for Wi-Fi sync (for example
after resetting its settings, or after *Reset Location & Privacy*) still announces itself, but
without a matching tag, and netmuxd skips it without logging anything at the default level.
Repeat steps 3–6 above and upload the new pairing file. A sleeping device drops off as well;
wake it before starting a backup by hand.

A device can also stay offline after it dropped off while it was awake, for example when an
access point restarted, or when it was locked the moment netmuxd tried to connect. netmuxd
doesn't look for it again until the device announces itself. iowncloud has netmuxd look again
by itself a minute later, and while a backup waits for the device; tap **Search again** on the
Devices page to do it right away.
