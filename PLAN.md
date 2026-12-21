# PLAN — Bluetooth proximity lock for KDE Plasma 6

## Goal

A KDE Plasma plugin that estimates how far a paired Bluetooth (LE) device is
from the computer and locks the current session when the device moves away.
Built the way KDE ships this kind of functionality on the current stack
(Plasma 6.8 / KDE Frameworks 6.32 / Qt 6.12):

- a **KDED module** (background service inside `kded6`, like BlueDevil,
  PowerDevil helpers, etc.) that does the monitoring, and
- a **System Settings module (QML KCM)** with KConfigXT settings for
  configuration and calibration.

Security first: the plugin only ever *locks*, never unlocks; it fails
closed once armed; no privileges beyond the user's session.

## Decisions (taken without blocking, review welcome)

| Topic | Decision | Alternatives |
|---|---|---|
| Language | C++20 + QML: mandated by the KDE plugin ABI (KDED modules and KCMs are C++ Qt plugins) | Python/Rust bindings exist but are not the KDE way and can't build a kded module |
| Bluetooth access | BluezQt (KF6) for the object model + a **dedicated system-bus connection** for the discovery session | raw QtDBus only; Qt Bluetooth (not used by Plasma) |
| RSSI source | BLE advertisements via `Adapter1.SetDiscoveryFilter{Transport=le, DuplicateData, RSSI=-127}` → BlueZ reports every RSSI change (bluez `src/adapter.c`, `device_set_rssi_with_delta(dev, rssi, 0)` when a proximity filter is set) | Connected-link RSSI needs CAP_NET_ADMIN (mgmt socket) → rejected |
| Distance | 1-D Kalman filter on RSSI + log-distance path-loss model, user calibrated (RSSI @ 1 m, exponent n) | |
| Lock | `org.freedesktop.ScreenSaver.Lock` (kscreenlocker), verified via `ActiveChanged`; fallback `org.freedesktop.login1.Session.Lock` (`session/auto`); retried until confirmed | |
| Licence | GPL-2.0-or-later (SPDX headers) | KDE's GPL-2.0-only OR GPL-3.0-only OR LicenseRef-KDE-Accepted-GPL |
| D-Bus names | kded module `proximitylock`, interface `org.kde.proximitylock` | rename if not upstreamed |

## Architecture

```mermaid
flowchart LR
  subgraph kded6
    M[ProximityLockModule<br/>KDEDModule + D-Bus status] --> C[ProximityLockController]
    C --> S[BluezProximitySource]
    C --> P[core: RssiFilter → DistanceEstimator → ProximityPolicy]
    C --> L[ScreenSaverLocker]
  end
  S -- BluezQt / system bus --> B[(bluetoothd)]
  L -- session bus --> K[(kscreenlocker)]
  L -. fallback, system bus .-> LD[(logind)]
  KCM[kcm_proximitylock<br/>QML + KConfigXT] -- proximitylockrc + KConfigWatcher --> M
  KCM -- D-Bus status --> M
```

Policy state machine:

```mermaid
stateDiagram-v2
  [*] --> Disabled
  Disabled --> WaitingForPresence: enabled
  WaitingForPresence --> Present: N samples ≤ arm distance
  Present --> Departing: distance > lock distance
  Departing --> Present: distance ≤ arm distance
  Departing --> Locking: far for LockDelay
  Present --> Locking: signal lost / BT unavailable
  Departing --> Locking: signal lost / BT unavailable
  Locking --> Locked: session lock confirmed
  Locking --> Locking: retry until confirmed
  Present --> Locked: locked by other means
  Locked --> WaitingForPresence: session unlocked
```

## Steps

- [x] 1. Toolchain: Arch container (Plasma 6.8.3, KF 6.32, Qt 6.12) — host has no compiler
- [x] 2. Verify BlueZ / BluezQt semantics (RSSI reporting, invalid values, Manager init requirements)
- [x] 3. CMake/ECM skeleton, KConfigXT settings (`proximitylock.kcfg`)
- [x] 4. `core` library: RssiFilter, DistanceEstimator, ProximityPolicy (pure, Qt Core only)
- [x] 5. Daemon: ProximitySource / SessionLocker interfaces + BluezQt and ScreenSaver implementations
- [x] 6. ProximityLockController + KDED module, D-Bus status interface, notifications
- [x] 7. QML KCM: device picker (paired devices), thresholds, live status, calibration
- [x] 8. Unit tests (core) + integration test (fake bluez + fake kscreenlocker on private buses)
- [x] 9. README (build/install/test), SECURITY.md (threat model, limitations)

- [x] 10. Runtime verification in container: real kded6 loads module, reacts to config, locks; KCM renders (screenshot checked)
- [x] 11. Self security review: remote device names escaped (notifications) / sanitised (KCM); failure notifications throttled

## Possible follow-ups

- BlueZ Advertisement Monitor API (passive scanning, per-device patterns) instead of discovery
- Optional "lock immediately if the device is absent at login" mode
- Translations (`Messages.sh` is in place)

## Open questions

1. Licence and D-Bus namespace (see table) — fine as chosen?
2. Should locking also be triggered when the device is *never* seen after login?
   Current choice: **no** — monitoring only arms after the device was seen near,
   otherwise every login without the device would lock immediately (lock loop).
3. Real hardware validation needs a paired BLE device (watch, tag, phone with an
   advertising app); automated tests use fakes.

---

# Iteration 2 — security levels and implementation choice (PROPOSAL, awaiting confirmation)

## Goal

Offer two security levels, chosen per enrolled device:

| Level | Proves | Distance from | Other side |
|---|---|---|---|
| **Basic** | Nothing cryptographic beyond bonding / RPA resolution by bluetoothd | PC-side RSSI of advertisements (current implementation) | Any paired BLE device that advertises continuously (tag, watch, phone app) |
| **Security+** | Possession of a non-exportable P-256 key in Secure Enclave / StrongBox, fresh per challenge | RSSI measured by the phone on the connection, **inside the signed response** | iPhone (iOS 26/27) or Android 16+/GrapheneOS with companion app |

Invariants for both: never unlock; fail closed once armed; relay stays unsolved
(documented). **No downgrade:** a device enrolled as Security+ is never evaluated
as Basic, a missing/invalid signature counts as "absent".

## Threat coverage

| Attack | Basic | Security+ |
|---|---|---|
| Clone address/name/adv data | ✗ (public/static address) / partly (RPA, only bonded IRK resolves) | ✓ |
| Replay recorded traffic | ✗ (within RPA lifetime, ~15 min) | ✓ nonce + counter |
| Answer reused for another PC | n/a | ✓ PC-ID + label bound into signature |
| Manipulated RSSI value | ✗ | ✓ RSSI is authenticated (AGENTS.md: authenticate security metadata) |
| Slow / long-distance relay | ✗ | partly (response deadline) |
| Link-layer relay (~ms added) | ✗ | ✗ (needs Channel Sounding / UWB) |
| Stolen locked phone | n/a | optional: key usable only while phone unlocked |

## Background feasibility on current phones (researched 2026-12)

iOS 26 / 27:
- TN3115: since iOS 26 only apps that set up the accessory with **AccessorySetupKit** are
  relaunched for Bluetooth events (state restoration); otherwise no relaunch after force quit,
  Bluetooth toggle, etc. (quoted by secondary sources; primary page not machine-readable — confirm manually).
- Background **peripheral** advertising: local name dropped, service UUIDs moved to the
  "overflow area" visible only to iOS scanners → a Linux PC cannot find a backgrounded
  iPhone app by service UUID. Phone-as-peripheral is fragile.
- iOS 27 adds a Channel Sounding API, but it requires AccessorySetupKit and **pauses in the
  background** (WWDC26 session 369) → not usable for locking; iPhone 16 lacks the hardware anyway.

Android 16 (GrapheneOS = AOSP, no Play Services needed):
- `CompanionDeviceManager.startObservingDevicePresence` (API 36) binds a
  `CompanionDeviceService` while the bonded device is in range/connected; RPA devices must
  be bonded via `createBond()`.
- `connectedDevice` foreground service: needs `BLUETOOTH_CONNECT`; no time limit documented;
  background-start restriction since Android 12 → CDM association grants the exemption.
- Android 17: no official BLE/FGS change found; one **unconfirmed** report of background
  scan throttling even with an FGS (Pixel) → the phone should not depend on scanning.

**Consequence — roles:** PC = BLE peripheral (BlueZ `LEAdvertisingManager1` + `GattManager1`),
phone = central that keeps a connection. Fits iOS (AccessorySetupKit, background central,
relaunch) and Android (CDM presence, no scanning). The PC cannot read connected-link RSSI
over D-Bus (`Device1.RSSI` is "inquiry or advertising" only; mgmt `Get Connection
Information` needs `CAP_NET_ADMIN`), so the phone measures RSSI (`CBPeripheral.readRSSI`,
`BluetoothGatt.readRemoteRssi`) and signs it.

Reliability risk (not security): if the OS suspends/kills the app, answers stop →
**false lock, never false unlock**.

## Security+ protocol (draft)

```mermaid
sequenceDiagram
  participant D as PC daemon (GATT peripheral via bluetoothd)
  participant P as Phone app (central, key in SE/StrongBox)
  Note over D,P: Enrollment: LE Secure Connections + Numeric Comparison,<br/>public key sent over encrypted link, fingerprint confirmed in KCM and app, pinned
  loop every 2 s
    D->>P: notify Challenge = ver ‖ pc_id ‖ phone_id ‖ counter(u64) ‖ nonce(32B)
    P->>P: rssi = readRSSI()
    P-->>D: write Response = rssi(i8) ‖ sig_DER
    D->>D: len checks → VerifyASN1(PK, SHA-256("proximitylock/v1/presence" ‖ challenge ‖ rssi))
    D->>D: counter matches outstanding, deadline met → sample; else → absent
  end
```

- GATT characteristics flagged `encrypt-authenticated-read/write`: BlueZ enforces an
  MITM-protected bond before any access.
- Signature ECDSA P-256/SHA-256 (FIPS 186-5); the only curve the Secure Enclave supports.
- Validate before work: response length ≤ 1 + 72 bytes, RSSI ∈ [-127, 20], counter == outstanding.
- One outstanding challenge at a time; deadline (initial 500 ms, tuned by spike); N missed → absent.
- Privacy: PC advertises a non-identifying service UUID and uses an RPA (`Privacy` in `main.conf`).
- Optional: key usable only while phone unlocked (iOS `…WhenUnlockedThisDeviceOnly`,
  Android `setUnlockedDeviceRequired`) — setting, off by default.

## Implementation choice: C++ (kded6, current) vs Go (godbus → bluetoothd)

Both talk to the **same bluetoothd D-Bus API** (BluezQt is a wrapper over it), so the
Bluetooth trust path is identical. Differences are the host process and the language.

| Aspect | C++ kded6 module (current) | Go daemon, systemd user service |
|---|---|---|
| Memory safety | ✗ (mitigated: Qt containers, hardening flags, sanitizers in CI possible) | ✓ (except `unsafe`/cgo; data races → test with `-race`) |
| Process isolation | ✗ shares `kded6` with ~20 modules; any crash stops locking | ✓ own process |
| Sandboxing | ✗ not per module | ✓ `NoNewPrivileges`, `RestrictAddressFamilies=AF_UNIX`, `MemoryDenyWriteExecute`, `SystemCallFilter`, … |
| Restart / watchdog | depends on kded6 | ✓ `Restart=on-failure`, `WatchdogSec=` |
| Crypto for Security+ | needs OpenSSL or QCA (extra dependency) | ✓ stdlib `crypto/ecdsa` (Go Cryptographic Module, FIPS 140-3) |
| Dependencies / patching | distro Qt/KF6, patched with the system | `godbus` only; static binary → rebuild for Go security releases |
| Trusted code base | Qt + KF6 + kded6 + other modules | Go runtime + stdlib + godbus |
| KDE integration | ✓ native KCM, KConfigXT, KNotification | KCM stays C++/QML (thin, over D-Bus); own KConfig INI reader; notifications via `org.freedesktop.Notifications` |
| GATT peripheral (Security+) | BluezQt `GattApplication`/`LEAdvertisement` | godbus object export |
| Tests | existing; D-Bus fakes reusable | port unit tests; D-Bus fakes reusable unchanged |
| Upstream to KDE | possible | unlikely |
| Effort | Basic done; Security+ added | rewrite daemon (core logic small), KCM adapted |

Verdict: for **Basic** the difference is small (isolation + sandboxing favour Go). For
**Security+** Go is measurably better: no extra crypto library, smaller trusted code base,
sandboxed process handling the signature verification.

## Steps — Go alternative in `go/` (started 2026-12-18)

Decision: the Go daemon is built **next to** the C++ kded6 module, in `go/`; nothing of
the C++ tree is removed. Only one of the two may run per session (both would lock;
harmless but duplicated). Basic level first, Security+ afterwards.

- [ ] 1. Spike on hardware: iOS AccessorySetupKit + background central ↔ BlueZ peripheral;
      Android CDM presence + central; measure response latency and RSSI stability;
      check whether a bonded iPhone's system advertisements resolve via IRK (Basic without app)
- [x] 2. Go module `go/` (`proximitylockd`): `internal/core` (address, filter, estimator, policy)
      ported from `src/core` with the same test vectors; stdlib only
- [x] 3. `internal/config`: strict reader for the same `proximitylockrc` (KConfig INI subset;
      reject `[$e]`/`[$i]` markers, duplicates, oversized files; out-of-range → disabled + error)
- [x] 4. `internal/bluez` (discovery RSSI, dedicated system-bus connection, sender check on
      `org.bluez` owner) + `internal/locker` (ScreenSaver → logind) + `internal/daemon` event loop;
      Go fakes of bluetoothd/ScreenSaver/logind on private dbus-daemons, the C++ scenarios plus
      spoofed RSSI, hostile device name, logind fallback; end-to-end test of `run()`
- [x] 5. systemd user unit with sandboxing; container build/test script `go/tools/test.sh`
  Deviations found while implementing (documented in `go/README.md`):
  - logind fallback resolves `XDG_SESSION_ID` → `User.Display` (`session/auto` does not work
    for a systemd user service, which is outside the session scope)
  - Go fakes instead of reusing the Qt fakes: keeps the Go suite self-contained (`go/tools/test.sh`)
  - system-wide `/etc/xdg/proximitylockrc` (KConfig cascading, `[$i]`) is not read → follow-up
  - verified: sandboxed run as transient user unit (`systemd-run --user` with the unit's properties)
- [ ] 6. Read-only D-Bus status interface + KCM support (per-device level, enrollment)
- [ ] 7. Security+ PC side: GATT application + advertisement, challenge/response, ECDSA verify
- [ ] 8. Companion apps: iOS (Swift: CoreBluetooth, CryptoKit, AccessorySetupKit), Android (Kotlin: CDM, Keystore/StrongBox) — platform APIs only
- [ ] 9. Security+ tests: protocol vectors, tampered signature, wrong PC-ID/label, replayed/old counter,
      late response, oversized/short input, downgrade attempt; integration with a fake phone on the private bus
- [ ] 10. Docs: README/SECURITY.md sections for the Go variant, changelog

## Open questions (iteration 2)

1. ~~Daemon language~~ → Go alternative in `go/`, C++ kept (2026-12-18).
2. iOS distribution: paid Apple Developer account acceptable (AccessorySetupKit app, otherwise 7-day builds)?
3. Android test device: Pixel 6 is past Google's 5-year support (Oct 2026) — keep or use Pixel 8+?
4. "Phone must be unlocked" binding: setting (off by default) — agreed?
5. Start with Basic in Go first and Security+ second — agreed?
