# Bluetooth Proximity Lock for KDE Plasma 6

Locks your Plasma session when a paired Bluetooth LE device (watch, phone,
tag) moves away from the computer. It only ever **locks**; unlocking stays
with the screen locker. Threat model and limitations: [SECURITY.md](SECURITY.md).

| Part | Where | Role |
|---|---|---|
| `proximitylockd` | [`go/`](go/README.md) | daemon (systemd user service): all logic, validation, config writes, notifications |
| `proximitysim` | [`go/`](go/README.md#proximity-simulator) | simulated device on private D-Bus buses, for testing without hardware |
| KDE integration | [`kde/`](kde/README.md) | System Settings page and Plasma widget — presentation only |
| Packaging | `packaging/arch/` | PKGBUILD (split: `proximitylock`, `proximitylock-devtools`) |
| C++ kded6 module | [`legacy/`](legacy/README.md) | first implementation, kept as reference; not built or maintained |

```mermaid
flowchart LR
  B[(bluetoothd)] -- RSSI --> D[proximitylockd<br/>filter → estimate → policy]
  D -- Lock --> L[(kscreenlocker / logind)]
  D -- status, settings over D-Bus --> UI[KCM + Plasma widget]
  D -- notifications --> N[(Plasma notifications)]
```

Build, test, install and the D-Bus interfaces: [go/README.md](go/README.md).
Planning and decisions: [PLAN.md](PLAN.md).

## Install

**Arch Linux** (package from the working tree):

```
packaging/arch/make-source.sh          # source tarball + checksum into the PKGBUILD
cd packaging/arch && makepkg -si       # proximitylock (+ proximitylock-devtools, optional)
```

**Arch Linux, released packages:** every published GitHub release gets
`proximitylock-*.pkg.tar.zst`, `proximitylock-devtools-*` and `SHA256SUMS`
attached by the workflow `.github/workflows/release-arch.yml`:

```
sha256sum --check --ignore-missing SHA256SUMS
gh attestation verify proximitylock-0.1.0-1-x86_64.pkg.tar.zst --repo mrwiora/blelock
sudo pacman -U proximitylock-0.1.0-1-x86_64.pkg.tar.zst
```

Releasing: set `project(VERSION)` in `CMakeLists.txt`, then publish a release with
the tag `vX.Y.Z` (the workflow refuses a tag that differs from the project version).
The same build runs locally: `docker run --rm -v "$PWD":/src:ro -v "$PWD/out":/out
archlinux:base-devel sh /src/packaging/arch/ci-build.sh X.Y.Z /out`.

**Other distributions** (needs Go, CMake, extra-cmake-modules, Qt 6.8+, KF 6.10+ incl. KCMUtils):

```
cmake -B build -DCMAKE_INSTALL_PREFIX=/usr -DKDE_INSTALL_LIBEXECDIR=lib
cmake --build build
sudo cmake --install build
sudo systemctl --global preset proximitylockd.service     # what the Arch package does
```

Then:

1. Pair the device in the Bluetooth settings.
2. System Settings › Security & Privacy › **Proximity Lock**: choose the device, Apply.

The daemon is enabled for every user (preset) and is also started on demand when the
settings page opens (D-Bus activation). The tray widget appears while it runs (from the
next login on). Installed files:

| Path | |
|---|---|
| `/usr/lib/proximitylockd` | daemon (started by systemd, not a user command) |
| `/usr/lib/systemd/user/proximitylockd.service`, `…/user-preset/80-proximitylockd.preset` | sandboxed user unit, enabled by default |
| `/usr/share/dbus-1/services/org.kde.proximitylockd.service` | D-Bus activation via the unit |
| `/usr/share/applications/proximitylockd.desktop` | notification identity |
| `/usr/lib/qt6/plugins/plasma/kcms/systemsettings/kcm_proximitylockd.so` | settings page |
| `/usr/share/plasma/plasmoids/org.kde.proximitylockd/` | tray widget |
| `/usr/bin/proximitysim` | simulator, only with `proximitylock-devtools` / `-DPROXIMITYLOCK_DEVTOOLS=ON` |

Settings: `~/.config/proximitylockd/proximitylockrc` (written by the daemon only).
