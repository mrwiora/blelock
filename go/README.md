# proximitylockd — Bluetooth proximity lock daemon

Standalone daemon (systemd user service) that locks the Plasma session when a
paired Bluetooth LE device moves away. It does all logic, validation, config
writes and notifications; the KDE parts in `../kde` (System Settings page,
Plasma widget) only present its state over D-Bus. The first C++ kded6
implementation is kept in `../legacy` as reference.

Status: *Basic* level (RSSI only). *Security+* (signed presence from a phone
app) is planned, see `../PLAN.md` "Iteration 2".

## Architecture

```mermaid
flowchart LR
  subgraph proximitylockd [proximitylockd — one event-loop goroutine]
    C[daemon.Controller] --> P[core: RSSIFilter → Estimator → Policy]
    C --> S[bluez.Source]
    C --> L[locker.Locker]
  end
  S -- "own system-bus connection<br/>signals only from org.bluez owner" --> B[(bluetoothd)]
  L -- "session bus<br/>ActiveChanged only from ScreenSaver owner" --> K[(kscreenlocker)]
  L -. "fallback: User.Display → Session.Lock" .-> LD[(logind)]
  CFG[(~/.config/proximitylockd/proximitylockrc)] -- "Settings1 writes / SIGHUP / stat poll" --> C
  KCM[kcm_proximitylock] -- writes --> CFG
```

| Package | Content | Dependencies |
|---|---|---|
| `internal/core` | address validation, Kalman filter, log-distance estimator, lock policy | stdlib |
| `internal/config` | strict reader for the KConfig file written by the KCM | stdlib |
| `internal/bluez` | discovery with RSSI filter, restart for stationary devices, owner-checked signals | godbus |
| `internal/locker` | ScreenSaver.Lock, confirmation timeout, logind fallback | godbus |
| `internal/daemon` | controller wiring the above | – |
| `internal/eventloop` | single-goroutine executor (no locks in components) | stdlib |
| `internal/textutil` | sanitising remote strings (device names) for logs/UI | stdlib |
| `internal/status` | `org.kde.proximitylockd.Status1`: read-only D-Bus properties | godbus |
| `internal/settingsapi` | `org.kde.proximitylockd.Settings1`: validated settings changes, paired devices, calibration | godbus |
| `internal/notify` | desktop notifications (`org.freedesktop.Notifications`) | godbus |
| `internal/dbusx` | exact-signature check for exported methods | godbus |
| `internal/sim`, `cmd/proximitysim` | proximity simulator: simulated device + control interface on private buses | godbus |
| `internal/fakes`, `internal/privatebus`, `internal/testbus` | fake bluetoothd/kscreenlocker/logind, private dbus-daemons (tests and simulator) | godbus |

Dependencies: `github.com/godbus/dbus/v5` (+ its `golang.org/x/sys`).

## Build and test

The host needs only Docker; everything runs in `golang:1.26` with `dbus-daemon`.

```
go/tools/test.sh          # gofmt, go vet, unit + integration + end-to-end tests (-race), PIE build
go/tools/test.sh vuln     # additionally govulncheck (pulls the newest Go 1.26 patch image)
go/tools/test.sh smoke    # additionally the real binaries against the simulator
go/tools/test.sh tidy     # update go.mod/go.sum
```

Tests never touch the real buses: they start their own `dbus-daemon`s and
fakes (`internal/testbus`, `internal/fakes`).

## Install

See the top-level [README](../README.md#install): one CMake build (or the Arch
package) installs the daemon to `/usr/lib/proximitylockd`, its systemd user unit
(generated from `packaging/proximitylockd.service.in`), the preset that enables
it for every user, the D-Bus activation file and the notification identity.

```
journalctl --user -u proximitylockd -f      # logs
systemctl --user status proximitylockd
```

Configure with System Settings › Security & Privacy › Proximity Lock
(`kcmshell6 kcm_proximitylockd`), the tray widget, or `Settings1` over D-Bus. The
daemon is the only writer of `~/.config/proximitylockd/proximitylockrc`
(systemd `ConfigurationDirectory=proximitylockd` makes exactly that directory
writable inside the sandbox). Hand edits are picked up on `SIGHUP` or within 5 s:

```
busctl --user call org.kde.proximitylockd /org/kde/proximitylockd org.kde.proximitylockd.Settings1 \
    SetSettings 'a{sv}' 2 DeviceAddress s AA:BB:CC:DD:EE:FF Enabled b true
```

Debug logging: `systemctl --user edit proximitylockd` → `Environment=PROXIMITYLOCKD_DEBUG=1`.

## D-Bus interfaces

Service `org.kde.proximitylockd` on the session bus, object `/org/kde/proximitylockd`
(introspectable).

**`org.kde.proximitylockd.Status1`** — read-only properties with
`org.freedesktop.DBus.Properties.PropertiesChanged` (only changed values;
immediately on state changes, otherwise at most once per second):

| Property | Type | |
|---|---|---|
| `State` | s | Disabled, WaitingForPresence, Present, Departing, Locking, Locked |
| `LockReason` | s | None, DeviceAway, SignalLost, BluetoothUnavailable |
| `Message` | s | human-readable summary |
| `Available`, `SourceReason` | b, s | Bluetooth source usable / why not |
| `DeviceName` | s | sanitised alias of the monitored device |
| `HasEstimate`, `Rssi`, `Distance` | b, d, d | filtered RSSI (dBm) and distance (m); 0 without estimate |
| `Enabled`, `LockDistance`, `ArmDistance` | b, d, d | active thresholds |
| `LastLockError`, `ConfigError` | s, s | |

Method `ReloadConfiguration()`.

**`org.kde.proximitylockd.Settings1`** — the daemon is the only writer of `proximitylockrc`:

| Method | |
|---|---|
| `GetSettings() → a{sv}` | `Enabled` b, `DeviceAddress` s, `LockDistance` d, `Hysteresis` d, `LockDelay` i, `SignalLossTimeout` i, `RssiAtOneMeter` i, `PathLossExponent` d |
| `GetDefaults() → a{sv}`, `GetLimits() → a{s(dd)}` | schema defaults, allowed ranges |
| `SetSettings(a{sv})` | partial update; exact value types, ranges, address format, "enabled needs a device"; atomic write (0600) and reload; nothing written on error |
| `ListPairedDevices() → a(ss)` | bonded devices (address, sanitised name) |
| `UseCurrentSignalAsReference() → i` | stores the current filtered RSSI as RSSI@1m |

```
busctl --user get-property org.kde.proximitylockd /org/kde/proximitylockd org.kde.proximitylockd.Status1 Distance
busctl --user call org.kde.proximitylockd /org/kde/proximitylockd org.kde.proximitylockd.Settings1 SetSettings 'a{sv}' 1 LockDelay i 15
```

Same-user processes can already edit the config file; `Settings1` does not widen
that boundary. Switching monitoring off — by any means — triggers a notification.

**Notifications** (`org.freedesktop.Notifications`, `desktop-entry` hint
`proximitylockd`, bodies HTML-escaped): monitoring active (low, transient),
locking + reason (transient), lock failed (critical, once per episode),
configuration error (once per distinct error), monitoring switched off.

## Proximity simulator

`proximitysim` simulates a paired BLE device on **private** buses it starts
itself (fake bluetoothd, kscreenlocker, logind), so the real daemon can be
driven without hardware and without touching the real session:

```mermaid
sequenceDiagram
  participant U as proximitysim (CLI)
  participant S as proximitysim serve
  participant D as proximitylockd
  U->>S: SetDistance / Walk (control interface)
  S-->>D: org.bluez RSSI changes (distance → RSSI, log-distance model + jitter)
  D->>D: filter → estimate → policy
  D-->>U: PropertiesChanged (watch)
  D->>S: ScreenSaver.Lock (fake, logind fallback)
```

```
# proximitysim: package proximitylock-devtools or -DPROXIMITYLOCK_DEVTOOLS=ON
proximitysim serve                             # terminal 1: buses + fakes + sample config
proximitysim exec -- /usr/lib/proximitylockd   # terminal 2: daemon on the simulated buses
proximitysim watch                             # terminal 3: daemon status
proximitysim distance 1                        # device near → Present
proximitysim walk 10 20                        # walk to 10 m in 20 s → Departing → Locked
proximitysim unlock                            # user unlocks; device still away → no relock
proximitysim advertise off                     # out of range → SignalLost
proximitysim power off                         # adapter off → BluetoothUnavailable
proximitysim lock-behaviour ignore             # screen locker never confirms → logind fallback
proximitysim name $'evil\n\e[31m'             # hostile device name (tests sanitising)
proximitysim status
proximitysim notifications                    # what the daemon notified
```

State lives in `$XDG_RUNTIME_DIR/proximitysim` (0700): bus sockets, `env`
(0600, read strictly by the CLI) and a sample `config/proximitylockd/proximitylockrc` that
`exec` passes as `XDG_CONFIG_HOME`. `exec` also drops `XDG_SESSION_ID`.
The simulator's calibration (`serve -p0 -60 -n 2`) matches the sample config,
so the daemon estimates the set distance back.

Control interface (simulated system bus): `org.kde.proximitylock.Simulator`,
`/org/kde/proximitylock/Simulator`, `org.kde.proximitylock.Simulator1` —
`SetDistance(d)`, `SetRssi(n)`, `SetJitter(u)`, `Walk(d,u)`, `SetAdvertising(b)`,
`SetPowered(b)`, `SetPaired(b)`, `RemoveDevice()`, `AddDevice()`, `SetName(s)`,
`Unlock()`, `SetLockBehaviour(s)`, `Status() → a{sv}`. Every argument is
range-checked, and the wire signature must match exactly (see below).

## Security

The invariants of `../SECURITY.md` hold; each has a test:

| Invariant | Test |
|---|---|
| never unlocks; disabled never locks | `TestDisablingStopsDiscovery`, `TestPolicyStartsDisabledAndNeverLocksDisabled` |
| fail closed once armed | `TestLocksOnSignalLoss`, `…AdapterPoweredOff`, `…DeviceRemoved`, `TestPolicyFailsClosed` |
| lock retried until confirmed, logind fallback | `TestFailedLockIsReportedAndRetried`, `TestLogindFallbackWhenScreenLockerDoesNotConfirm` |
| paired devices only | `TestUnpairedDeviceIsNeverUsed` |
| lock state only from the ScreenSaver owner | `TestSpoofedActiveChangedIsIgnored` |
| RSSI / owner changes only from bluetoothd | `TestSpoofedRSSIIsIgnored`, `TestSignalsAcceptedOnlyFromOwnerWithValidValues`, `TestOwnerChangeOnlyFromBusDaemon` |
| remote strings sanitised | `TestHostileDeviceNameIsSanitized`, `TestForDisplay` |
| config validated, flags/expansion rejected | `TestRejections`, `TestEntryFlagsRejectedExplicitly` |

| simulator arguments: exact signature + ranges | `TestInvalidInputRejected` |
| settings changes: types, ranges, nothing written on error; switching off announced | `TestSettingsInterface`, `TestWriteRejectsInvalid` |
| read-only status properties, unknown/wrong calls rejected | `TestStatusProperties` |
| notifications escaped, lock failure shown once | `TestNotifications` |

The security tests were mutation-checked: disabling each check makes its test fail.

**godbus pitfall:** for exported methods godbus converts mismatched argument
types with `reflect.Convert`, which wraps numbers silently (an `int32` 65476
becomes `int16` −60, a `double` is truncated to `uint32`). Every exported
method with arguments must check the wire signature first
(`dbusx.ExactSignature`), and `Settings1.SetSettings` checks each variant type.

Limitation specific to this variant: when the daemon stops (crash loop,
`systemctl --user stop`), nothing locks. On a lost bus connection it requests
a lock first if armed; keep an idle-lock timeout as backstop.
