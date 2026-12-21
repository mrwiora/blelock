# KDE integration for proximitylockd

Presentation only: the Go daemon (`../go`) does all logic, validation and
config writes. Both parts talk to it over D-Bus (`org.kde.proximitylockd`,
interfaces `Status1` and `Settings1`, see `../go/README.md`).

| Part | Where | Notes |
|---|---|---|
| System Settings page | `kcm/` | *Security & Privacy › Proximity Lock*. QML plus ~40 lines of C++ boilerplate (System Settings loads KCM QML only through a compiled `KQuickConfigModule` plugin). Device picker, thresholds, calibration, live status, "Start and enable service". |
| Plasma widget | `plasmoid/org.kde.proximitylockd/` | Pure QML. The system tray loads it automatically while the daemon runs (`X-Plasma-DBusActivationService` **plus** `KPlugin.EnabledByDefault`: without the latter the tray ignores a newly installed applet); shown in the tray while armed, otherwise in the overflow. Icon by state, distance gauge, on/off switch; the applet's own "Configure…" opens the settings page. |
| D-Bus client | `kcm/ui/DaemonClient.qml` (+ identical copy in the widget) | Normalises values: `org.kde.plasma.workspace.dbus` returns strings and numbers wrapped as `{value: …}`; explicit call signatures must be written as a struct, e.g. `(a{sv})`, or the call is sent without a body. |

Notes from the test in a real Plasma 6.8.4 session (qemu-lab VM, see PLAN.md):
do not replace a `ComboBox`'s `contentItem` (Breeze expects a `TextField` and the
popup breaks); the settings page keeps unsaved edits when the daemon restarts and
follows changes made elsewhere (widget switch) otherwise.

Both use `org.kde.plasma.workspace.dbus`, a Plasma QML module without
KDE Frameworks API guarantees (verified with Plasma 6.8).

## Build, test

```
kde/tools/test.sh
```

In an Arch/Plasma container: builds everything from the top-level CMake (same
options as the PKGBUILD), installs it and checks the install layout (daemon path,
unit `ExecStart`, preset, D-Bus activation file, KCM, widget), starts `proximitysim` + `proximitylockd` on
private buses, runs the QML tests (`autotests/tst_daemonclient.qml`: the D-Bus
layer against the real daemon, strict type checks, rejected input), loads the
KCM (`kcmshell6`) and the widget (`plasmawindowed`) under Xvfb, fails on QML
errors and stores screenshots in `kde/.screenshots/` (gitignored).

## Install

Built and installed together with the daemon from the top-level
`CMakeLists.txt` or the Arch package, see the top-level [README](../README.md#install).
Opening the settings page starts the daemon through D-Bus activation if it is
not running yet. The widget appears in the system tray while the daemon runs
(after the next login when installed into a running session; or
`systemctl --user restart plasma-plasmashell`).
