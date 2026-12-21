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

## Iteration 2b — D-Bus status interface and proximity simulator (started 2026-12-19)

Goal: drive the real daemon with a **simulated device over D-Bus**: set a distance (or
walk the device away), watch the daemon's estimate and state, without Bluetooth
hardware and without touching the real bluetoothd / screen locker.

```mermaid
flowchart LR
  CLI["proximitysim distance 4.5 / walk 10 20s / status"] -- "control (private system bus)" --> SIM
  subgraph SIM [proximitysim serve — own private buses]
    FB[fake bluetoothd<br/>simulated device] --- FS[fake ScreenSaver] --- FL[fake logind]
  end
  D[proximitylockd<br/>DBUS_*_BUS_ADDRESS from env file] -- org.bluez --> FB
  D -- ScreenSaver / logind --> FS
  W["proximitysim watch"] -- "org.kde.proximitylockd.Status1 (private session bus)" --> D
```

Steps:
- [x] 1. `org.kde.proximitylockd.Status1` on the session bus (`/org/kde/proximitylockd`):
      `GetStatus() → a{sv}`, `ReloadConfiguration()`, signal `StatusChanged(a{sv})`
      (immediately on state change, otherwise ≤ 1/s); introspectable; read-only
- [x] 2. `internal/privatebus`: start dbus-daemons (shared by tests and the simulator)
- [x] 3. Fake bluetoothd: configurable device address/name
- [x] 4. `internal/sim`: control interface `org.kde.proximitylock.Simulator1` on the private
      system bus — SetDistance, SetRssi, SetJitter, Walk, SetAdvertising, SetPowered, SetPaired,
      RemoveDevice, AddDevice, SetName, Unlock, SetLockBehaviour, Status; strict input validation;
      distance → RSSI with the same log-distance model (simulator calibration)
- [x] 5. `cmd/proximitysim`: `serve` (private buses only, env file in `$XDG_RUNTIME_DIR`, 0600),
      client subcommands, `watch` (daemon status signal)
- [x] 6. Tests: status interface, control validation, end-to-end sim → daemon → lock; docs

Found while implementing: godbus converts mismatched argument types of exported
methods with `reflect.Convert` (silent wrap-around) → simulator methods check the exact
wire signature. Smoke test of the real binaries: `go/tools/test.sh smoke`.
Step 6 of iteration 2 (status interface) is done by step 1 here; KCM support is still open.

Safety: the simulator only ever runs on buses it starts itself; it never connects to the
real session or system bus, so it cannot claim `org.freedesktop.ScreenSaver` in the user session.

## Iteration 3 — KDE integration for the Go daemon (confirmed 2026-12-19)

Decision (2026-12-19): only the Go variant is developed further; the C++ tree is reference
material. The daemon keeps all logic; KDE integration is **presentation and settings only**.

### What KDE offers (verified in the Plasma 6.8 / KF 6.32 container)

| Need | No compiled code? | Basis |
|---|---|---|
| Plasma widget (tray icon + popup) | ✓ pure QML package | `org.kde.plasma.workspace.dbus`: `Properties` (live, follows PropertiesChanged), `SignalWatcher`, `asyncCall`, `DBusServiceWatcher` — Plasma-internal QML API, no KF stability guarantee |
| System Settings page (KCM) | ✗ | KCMUtils loads `main.qml` only from a compiled `KQuickConfigModule` plugin → thin C++ shim (no logic) |
| Notifications | ✓ from Go | `org.freedesktop.Notifications` + `proximitylockd.notifyrc` (events configurable in Plasma's notification settings) |

### Proposed architecture

```mermaid
flowchart LR
  subgraph go [proximitylockd — all logic, validation, config writes]
    ST[Status1<br/>D-Bus properties + PropertiesChanged]
    SE[Settings1<br/>Get/Set a{sv}, ListPairedDevices, UseCurrentSignalAsReference]
    N[notifications]
  end
  W[Plasma widget<br/>pure QML] -- Properties --> ST
  W -- asyncCall --> SE
  K[KCM: QML + ~40 lines C++ boilerplate<br/>or settings inside the widget] -- asyncCall --> SE
  K -- Properties --> ST
  N --> NS[(Plasma notifications)]
  SE -- strict writer, atomic, 0600 --> CFG[(proximitylockrc)]
```

- **Status1 → D-Bus properties** (`State`, `Distance`, `Rssi`, `Available`, `DeviceName`, `Message`, …)
  with `PropertiesChanged` (≤ 1/s, immediate on state change): QML binds to them without polling.
- **Settings1** (new, validated with the same rules as the file reader, exact signatures):
  `GetSettings() → a{sv}`, `SetSettings(a{sv})`, `ListPairedDevices() → a(ss)` (names sanitised),
  `UseCurrentSignalAsReference()`. The daemon is the only writer of `proximitylockrc`
  (atomic, 0600, KConfig-compatible).
- **Notifications** from Go: armed, locking (reason), lock failed, configuration error, and
  **"monitoring disabled"** whenever it is switched off, so silent disabling by another
  same-user process is visible.
- **Widget**: tray icon colour/shape by state, popup with distance gauge, signal, device,
  status message, enable switch, link to settings; hides when the daemon is not running.
- **Settings UI**: device picker (paired devices from the daemon), lock distance/hysteresis/delays,
  calibration ("device is 1 m away now"), live values.

Security notes: same-user processes can already edit the config file; Settings1 does not
widen that boundary, but makes changes visible (notification) and validated. Nothing in the
UI path can unlock. Device names are sanitised in the daemon and rendered as plain text in QML.

### Steps (after confirmation)

- [x] 1. Status1 as D-Bus properties + PropertiesChanged (keep GetStatus for CLI)
- [x] 2. Strict KConfig writer + Settings1 (validation shared with the reader), tests incl. negative cases
- [x] 3. Notifications (+ notifyrc), tested against a fake notification server on the private bus
- [x] 4. Plasma widget (pure QML), tested with the simulator (`proximitysim exec -- plasmawindowed`) + screenshot in the KDE container
- [x] 5. Settings UI (variant per open question 2), tested with the simulator
- [x] 0. Move the C++ tree to `legacy/`
- [x] 6. Packaging: install layout (binary, unit, widget, KCM, .desktop), `go/README.md`, `kde/README.md`

Found while implementing (verified in the Plasma 6.8 container):
- `org.kde.plasma.workspace.dbus` sends a call with an **empty body** when an explicit
  signature is not written as a struct (`a{sv}` → must be `(a{sv})`).
- Strings and numbers from GetAll / method replies arrive in QML wrapped as `{value: …}`;
  booleans and later PropertiesChanged values arrive plain → `DaemonClient` normalises
  everything; QML tests compare strictly so a regression fails.
- Plain JS integers are encoded as int32 even for double settings → typed wrappers
  (`new DBus.double`, `new DBus.int32`) for every Settings1 value.
- Screenshots caught what the first tests did not (empty error banners, NaN distance):
  `kde/tools/test.sh` keeps producing them for review.

### Installation test in a real Plasma session (2026-12-21, qemu-lab VM `arch-kde`, Plasma 6.8.4 / KF 6.33 / Qt 6.12)

Built and installed in the VM (Go tests pass there too); daemon as the real sandboxed
systemd user unit, `proximitysim` as the only fake (bluetoothd, via a TEST-ONLY drop-in
setting `DBUS_SYSTEM_BUS_ADDRESS`); session bus, KCM, widget, notifications and
kscreenlocker real.

Verified: KRunner finds the page; "Start and enable service" enables/starts the unit;
device picker, Apply, file written 0600; live status; notifications with app name/icon;
tray widget; **walking the device away locked the real screen** (Departing → lock after
exactly LockDelay, kscreenlocker confirmed in 28 ms); unlock while away → no relock;
device back → re-armed; widget switch off → file + "switched off" notification.

Bugs found only there, fixed:
- **Sandbox blocked config writes** (`ProtectHome=read-only`): config moved to
  `~/.config/proximitylockd/` with `ConfigurationDirectory=proximitylockd`
  (**breaking**: old `~/.config/proximitylockrc` is ignored); the KConfig notify trigger was removed.
- ComboBox `contentItem` override broke the Breeze popup (TypeError on click).
- Widget not shown in the tray: needs `KPlugin.EnabledByDefault: true`.
- Daemon restart discarded unsaved KCM edits; KCM did not follow changes made in the widget.
- Duplicate title and configure button in the tray popup.

qemu-lab feedback (black screen: ~20 s llvmpipe glamor probe in Xorg + slow first boot;
readiness wait; text-only file transfer) reported to the `mcp-qemu-lab` session via Herdr.

### Decisions (2026-12-19)

- Settings: **System Settings KCM** (QML + thin C++ boilerplate, no logic) **and** a pure-QML tray widget.
- C++ tree moved to `legacy/` (reference only, not built).
- Notifications: yes, all listed events. Sent directly by Go (`desktop-entry` hint + a
  NoDisplay `.desktop` file, so Plasma lists the app in its notification settings). A
  `notifyrc` is not shipped: per-event settings are applied by KNotification in the sender,
  which a Go daemon does not use.

### Former open questions (iteration 3)

1. Widget + notifications as the main UX — agreed?
2. Settings: **(a)** System Settings KCM with thin C++ boilerplate (discoverable, the KDE way;
   needs CMake/KF6 build), or **(b)** settings page inside the widget (pure QML, no C++ at all)?
3. C++ tree (`src/`, `autotests/`, root CMake, `tools/container/`): keep as reference, move to
   `legacy/`, or delete? (Deleting **breaks** the kded6 install path and the C++ test suite.)

## Iteration 4 — simplified build and installation (confirmed 2026-12-21)

Goal: install = package, pair, pick the device. No manual service start, no second
build system for users, simulator not in the normal install.

```mermaid
flowchart LR
  SRC[source tree] -->|"cmake (builds Go via go build)"| B[build]
  B -->|cmake --install| FS["/usr/lib/proximitylockd/proximitylockd<br/>systemd user unit + preset<br/>D-Bus activation file<br/>notification .desktop<br/>KCM plugin + Plasma widget"]
  PKG["PKGBUILD (Arch)"] -->|makepkg -si| FS
  FS -->|"preset: enabled for all users"| U[daemon in every session]
  FS -->|"D-Bus activation: KCM/widget start it if needed"| U
```

- [x] 1. Top-level `CMakeLists.txt`: builds the daemon with `go build` (custom target), the KCM and
      widget (`kde/`), installs everything; option `PROXIMITYLOCK_DEVTOOLS` (default OFF) for
      `proximitysim`; `ctest` runs the Go tests
- [x] 2. Daemon moves to `/usr/lib/proximitylockd/proximitylockd` (libexec: not a user command);
      unit generated from `proximitylockd.service.in`
- [x] 3. Systemd user preset (`enable proximitylockd.service`) and D-Bus activation file
      (`org.kde.proximitylockd.service`, `SystemdService=proximitylockd.service`)
- [x] 4. `packaging/arch/PKGBUILD`: split packages `proximitylock` and `proximitylock-devtools`;
      `.install` applies the preset globally on install, disables on removal
- [x] 5. KDE container test builds and installs from the top level (checks the install layout)
- [x] 6. Fresh qemu-lab VM: build with makepkg, install with pacman, log in, verify without manual steps
- [x] 7. Docs: root README "Install", go/README, kde/README

Decisions: enabling the user unit by default is safe because the daemon idles until a device is
configured; D-Bus activation also covers systems that ignore presets.

Verified in a fresh qemu-lab VM (arch-kde 20261221): `makepkg -si` (check() runs the Go suite),
preset applied globally, daemon running right after the first login without any manual step,
settings page restarts a stopped daemon via D-Bus activation, `pacman -R` removes everything incl.
the global enable link (user settings stay). Known: a daemon already running in a session keeps
running after package removal until logout; Go binary no longer stripped by CMake (makepkg strips).

## Iteration 5 — Arch packages from a GitHub release (2026-12-21)

Goal: publishing a GitHub release builds the Arch packages in CI and attaches them to the
release, with checksums and build provenance.

```mermaid
flowchart LR
  R[release published<br/>tag vX.Y.Z] --> B["build (archlinux container, read-only token)<br/>packaging/arch/ci-build.sh:<br/>version check → make-source.sh → makepkg (check() = Go tests)"]
  B --> A[artifact: *.pkg.tar.zst + SHA256SUMS<br/>+ build provenance attestation]
  A --> P["publish (contents: write)<br/>gh release upload"]
```

- [x] 1. `packaging/arch/ci-build.sh`: validated version, tag must equal `project(VERSION)` in
      CMakeLists.txt, unprivileged `makepkg`, SHA256SUMS; runnable locally in Docker
- [x] 2. `.github/workflows/release-arch.yml`: on `release: published` (+ manual run without upload);
      actions pinned by commit SHA, image pinned by digest, least-privilege permissions per job,
      no untrusted input expanded in shell
- [x] 3. Local run of ci-build.sh in the pinned image; docs

Not included: package signing (needs a key and secret management; open question).
Verified locally in the pinned image (full makepkg incl. Go tests, 3 packages + SHA256SUMS),
negative version cases rejected, workflow clean under actionlint (incl. shellcheck). The workflow
itself has not run on GitHub yet: the repository has no remote.

## Open questions (iteration 2)

1. ~~Daemon language~~ → Go alternative in `go/`, C++ kept (2026-12-18).
2. iOS distribution: paid Apple Developer account acceptable (AccessorySetupKit app, otherwise 7-day builds)?
3. Android test device: Pixel 6 is past Google's 5-year support (Oct 2026) — keep or use Pixel 8+?
4. "Phone must be unlocked" binding: setting (off by default) — agreed?
5. Start with Basic in Go first and Security+ second — agreed?
