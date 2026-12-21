# Bluetooth Proximity Lock for KDE Plasma 6

Locks your Plasma session when a paired Bluetooth LE device (watch, phone,
tag) moves away from the computer.

- **kded6 module** `proximitylock`: background monitoring (the same mechanism BlueDevil and other Plasma services use)
- **System Settings module** *Security & Privacy → Proximity Lock*: device selection, thresholds, calibration, live status
- Targets Plasma 6.8 / KDE Frameworks 6.32 / Qt 6.12 (minimums: KF 6.10, Qt 6.8)

It only ever **locks**. Unlocking stays with the screen locker. See
[SECURITY.md](SECURITY.md) for the threat model and limitations.

## How it works

```mermaid
sequenceDiagram
    participant D as BLE device
    participant B as bluetoothd
    participant K as kded6 / proximitylock
    participant L as kscreenlocker
    K->>B: SetDiscoveryFilter(le, RSSI=-127, DuplicateData) + StartDiscovery<br/>(own system-bus connection)
    loop every advertisement
        D-->>B: ADV_IND
        B-->>K: PropertiesChanged(Device1.RSSI)
        K->>K: Kalman filter → log-distance estimate → policy
    end
    Note over K: far > LockDelay, or no signal > SignalLossTimeout,<br/>or Bluetooth gone
    K->>L: org.freedesktop.ScreenSaver.Lock()
    L-->>K: ActiveChanged(true)
    Note over K: (no confirmation → logind Session.Lock, retried)
```

Distance: `d = 10^((RSSI@1m − RSSI) / (10·n))`, with *RSSI@1m* and *n*
calibrated in the KCM.

| State | Meaning |
|---|---|
| Disabled | Feature off or configuration invalid |
| WaitingForPresence | Enabled, device not (yet) seen within `LockDistance − Hysteresis` |
| Present | Armed |
| Departing | Beyond `LockDistance`, `LockDelay` running |
| Locking | Lock requested, repeated until confirmed |
| Locked | Waiting for the user to unlock; then back to WaitingForPresence |

## Source layout

| Path | Content |
|---|---|
| `src/core/` | Pure logic: `RssiFilter`, `DistanceEstimator`, `ProximityPolicy`, address validation (Qt Core only) |
| `src/settings/` | KConfigXT schema `proximitylock.kcfg` + validation into runtime config |
| `src/daemon/` | `ProximitySource`/`SessionLocker` interfaces, BluezQt and ScreenSaver implementations, `ProximityLockController`, `ProximityLockModule` (KDED) |
| `src/kcm/` | QML KCM (`KQuickManagedConfigModule`) |
| `autotests/` | Unit tests; `integration/` runs the real daemon classes against fake bluetoothd + kscreenlocker on private D-Bus buses |
| `tools/container/` | Reproducible build/test container |

New sensors (e.g. a different radio) implement `ProximitySource`; other lock
back ends implement `SessionLocker`. The controller and policy stay untouched.

## Build and install

Dependencies (Arch package names): `extra-cmake-modules qt6-base qt6-declarative
bluez-qt kconfig kcoreaddons kdbusaddons ki18n knotifications kcmutils kirigami`.

```sh
cmake -B build -G Ninja -DCMAKE_BUILD_TYPE=RelWithDebInfo -DCMAKE_INSTALL_PREFIX=/usr
cmake --build build
sudo cmake --install build
```

Then load the module without logging out (it autoloads from the next login on):

```sh
qdbus6 org.kde.kded6 /kded org.kde.kded6.loadModule proximitylock
```

and open *System Settings → Security & Privacy → Proximity Lock*, or:

```sh
kcmshell6 kcm_proximitylock
```

### Setup

1. Pair the device in *System Settings → Bluetooth* (pairing is required).
2. Select it, enable *Lock the screen when the device moves away*, apply.
3. Calibrate: hold the device 1 m from the computer for a few seconds and press
   *Use Current Signal as 1 m Reference*, then apply. Walk away and watch *Live
   Status* to tune *Lock at distance* and *Environment factor*.

## Tests

No local toolchain needed; everything runs in a container (Docker):

```sh
tools/container/build-and-test.sh          # build, unit tests, integration tests
tools/container/build-and-test.sh smoke    # + real kded6 loading the module
```

Natively, with the dependencies plus `dbus`:

```sh
ctest --test-dir build --output-on-failure
```

The integration test never touches the real buses: `run-with-private-buses.sh`
starts two private `dbus-daemon`s, and the fake services refuse to start
without them.

## Debugging

```sh
# status
qdbus6 org.kde.kded6 /modules/proximitylock org.kde.proximitylock.state
qdbus6 org.kde.kded6 /modules/proximitylock org.kde.proximitylock.estimatedDistance
# logs (info level by default; enable debug with kdebugsettings or qtlogging.ini)
journalctl --user -f | grep -i proximitylock
```

## Licence

GPL-2.0-or-later, see `LICENSES/`.

## Go alternative

`go/` contains a standalone Go daemon (systemd user service) with the same
behaviour and configuration file, run instead of the kded6 module. See
[`go/README.md`](go/README.md).
