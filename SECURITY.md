# Security model

> The sections up to "Reporting" were written for the C++ kded6 module (now in
> `legacy/`); the threat model, guarantees and limitations apply unchanged to the Go
> daemon. Go-specific differences follow at the end.

## What this protects against

The user walks away from an unlocked computer and forgets to lock it. The
plugin notices that the user's paired Bluetooth device (phone, watch, tag) has
gone and locks the session.

It is a **convenience safety net on top of** the normal screen locker. It does
not replace locking manually or the idle timeout.

## Guarantees

| Property | How |
|---|---|
| Never unlocks | No code path calls anything except `Lock`. Unlocking is entirely kscreenlocker's business (password, fingerprint…). |
| Fails closed once armed | After the device was seen near, *every* loss of information locks: device out of range for `LockDelay`, no advertisement for `SignalLossTimeout`, adapter powered off / rfkill, bluetoothd gone, device removed/unpaired/blocked, discovery cannot be (re)started. |
| Lock is enforced | The lock request is repeated every 5 s until kscreenlocker confirms it via `ActiveChanged`. If `org.freedesktop.ScreenSaver.Lock` fails or does not confirm within 5 s, it escalates to `org.freedesktop.login1.Session.Lock` (system bus, name only ownable by root). A failure triggers a critical notification. |
| No lock loops | Monitoring arms only after the device was seen within the arm distance (`LockDistance − Hysteresis`) from ≥ 3 samples. After an unlock it re-arms only once the device is near again. |
| Bonded devices only | The device must be paired (bonded). With LE privacy BlueZ resolves the device's rotating private addresses with the IRK from pairing; an unpaired device would be identified only by an address anyone can advertise. |
| Isolated discovery session | Discovery runs on a dedicated system-bus connection, so other kded modules sharing the default connection cannot stop it or replace its filter. When kded exits, BlueZ ends the session. |
| Lock state from the real locker only | `ActiveChanged` is only accepted from the current owner of `org.freedesktop.ScreenSaver`; a spoofed signal from another client cannot pause monitoring (covered by `spoofedActiveChangedIsIgnored`). |
| Untrusted configuration | `proximitylockrc` is re-validated on every load (address format, all ranges). An invalid configuration disables monitoring and notifies; there are no silent fallbacks. |
| Untrusted remote strings | Device names are set by the remote device. They are HTML-escaped in notifications and stripped of markup/control characters in the KCM. |
| Least privilege | Runs as the user inside kded6. No setuid, no polkit actions, no raw HCI/mgmt sockets, no network. |
| Minimal D-Bus surface | `/modules/proximitylock` exposes read-only status plus `reloadConfiguration()` (re-reads the user's own file). Nothing can disable monitoring or change settings over D-Bus. |

## Known limitations (inherent, not fixable in this plugin)

1. **Relay / replay attacks keep the session unlocked.** BLE advertisements are
   not authenticated. An attacker who relays the device's advertisements (or
   replays a captured resolvable private address within its ~15 min lifetime)
   can make the device appear near. This only *prevents* a lock; it can never
   unlock. Use a short idle timeout as a second line of defence.
2. **RSSI is a poor distance meter.** Bodies, walls, pockets and orientation
   change RSSI by 10–20 dB. Expect metre-level errors; calibrate in the room
   where the computer is used and prefer a generous `LockDelay`.
3. **The device must advertise.** Only BLE advertisements are measured. Most
   watches, fitness bands and tags advertise continuously. Phones often only
   advertise while an app requests it; Classic-only (BR/EDR) devices do not work.
   A device that stops advertising looks exactly like a device that left, so
   the session locks (fail closed).
4. **Same-user processes are trusted.** Anything running as the user can edit
   `proximitylockrc`, unload the kded module or kill kded6. This is the
   desktop's trust boundary; such a process could just as well read the screen.
5. **Active scanning.** BlueZ's discovery API scans actively, so the adapter
   sends scan requests and is visible to nearby devices while monitoring.
   (BlueZ's Advertisement Monitor API would allow passive scanning but needs
   per-device advertisement patterns; possible future work.)
6. **Power.** Continuous LE scanning costs some power on laptops.

## Standards and sources consulted

- Bluetooth Core Spec v5.4, Vol 2 Part B §1.2 (BD_ADDR), Vol 4 Part E §7.7.65.2 (RSSI range −127…+20 dBm), Vol 3 Part C §10.7 (LE privacy / RPA resolution).
- BlueZ `doc/org.bluez.Adapter.rst` (`SetDiscoveryFilter`), `src/adapter.c` (`device_set_rssi_with_delta`, filter merging, RSSI invalidation on discovery stop).
- freedesktop.org `org.freedesktop.ScreenSaver`; systemd `org.freedesktop.login1(5)` (`Session.Lock`, `session/auto`).
- freedesktop.org Desktop Notifications Specification (body markup).

## Reporting

Please report vulnerabilities privately to the maintainers instead of opening a public issue.

## Go daemon (`go/`)

Same guarantees as above, with these differences:

- Runs as its own sandboxed systemd user service instead of inside `kded6`.
- BlueZ signals are accepted only from the unique-name owner of `org.bluez`
  (bus match rule and an in-process check), owner changes only from the bus daemon.
- The configuration reader rejects KConfig entry flags (`[$e]` shell expansion,
  `[$i]`), locales, duplicates, unknown keys and files over 64 KiB.
- **Limitation:** if the daemon is stopped or crash-loops, nothing locks. On a
  lost bus connection while armed it requests a lock before exiting. Keep an
  idle-lock timeout as a backstop.
- The daemon is the only writer of its configuration
  (`~/.config/proximitylockd/proximitylockrc`, mode 0600). Its sandbox
  (`ProtectHome=read-only`) allows writes only to that directory
  (`ConfigurationDirectory=`). Switching monitoring off is always announced by a
  notification.
- **Limitation:** admin defaults in `/etc/xdg` are not read.
