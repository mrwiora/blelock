# proximitylockd — Go alternative to the kded6 module

Standalone daemon (systemd user service) that locks the Plasma session when a
paired Bluetooth LE device moves away. Same behaviour, configuration file and
policy as the C++ kded6 module in `../src`; it talks to the same `bluetoothd`
over D-Bus. Only **one** of the two may run per session.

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
  CFG[(~/.config/proximitylockrc)] -- "KConfig notify / SIGHUP / stat poll" --> C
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
| `internal/fakes`, `internal/testbus` | fake bluetoothd/kscreenlocker/logind, private dbus-daemons (tests only) | godbus |

Dependencies: `github.com/godbus/dbus/v5` (+ its `golang.org/x/sys`).

## Build and test

The host needs only Docker; everything runs in `golang:1.26` with `dbus-daemon`.

```
go/tools/test.sh          # gofmt, go vet, unit + integration + end-to-end tests (-race), PIE build
go/tools/test.sh vuln     # additionally govulncheck (pulls the newest Go 1.26 patch image)
go/tools/test.sh tidy     # update go.mod/go.sum
```

Tests never touch the real buses: they start their own `dbus-daemon`s and
fakes (`internal/testbus`, `internal/fakes`).

## Install (manual)

```
CGO_ENABLED=0 go build -trimpath -buildmode=pie -ldflags=-s -o proximitylockd ./cmd/proximitylockd
sudo install -m 0755 proximitylockd /usr/bin/proximitylockd
install -Dm 0644 packaging/proximitylockd.service ~/.config/systemd/user/proximitylockd.service
systemctl --user daemon-reload
systemctl --user enable --now proximitylockd.service
journalctl --user -u proximitylockd -f
```

Configure with the KCM (`kcmshell6 kcm_proximitylock`) or by hand; the daemon
reloads on KConfig change notifications, `SIGHUP`, or within 5 s of a file change:

```
kwriteconfig6 --file proximitylockrc --group General --key DeviceAddress AA:BB:CC:DD:EE:FF
kwriteconfig6 --file proximitylockrc --group General --key Enabled --type bool true --notify
```

Make sure the kded6 module is not loaded at the same time:

```
qdbus6 org.kde.kded6 /kded org.kde.kded6.unloadModule proximitylock
qdbus6 org.kde.kded6 /kded org.kde.kded6.setModuleAutoloading proximitylock false
```

Debug logging: `systemctl --user edit proximitylockd` → `Environment=PROXIMITYLOCKD_DEBUG=1`.

## Differences to the C++ module

| | C++ kded6 module | Go daemon |
|---|---|---|
| Process | inside `kded6` | own process, systemd sandbox (`packaging/`) |
| Restart on crash | with kded6 | `Restart=on-failure`; locks before exiting on a fatal bus error while armed |
| BlueZ signals | BluezQt | owner-checked: accepted only from the unique name owning `org.bluez` |
| logind fallback | `session/auto` | `XDG_SESSION_ID` → `User.Display` (`session/auto` does not resolve for user services) |
| Status / notifications | D-Bus status interface + KNotification | journal only (D-Bus status: PLAN step 6) |
| Config file | KConfigXT | strict reader: rejects `[$e]`/`[$i]` flags, locales, duplicates, unknown keys, files > 64 KiB; system-wide `/etc/xdg` defaults are **not** read |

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

The security tests were mutation-checked: disabling each check makes its test fail.

Limitation specific to this variant: when the daemon stops (crash loop,
`systemctl --user stop`), nothing locks. On a lost bus connection it requests
a lock first if armed; keep an idle-lock timeout as backstop.
