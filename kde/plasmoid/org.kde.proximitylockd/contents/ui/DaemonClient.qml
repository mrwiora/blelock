// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// D-Bus client for proximitylockd, shared by the KCM and the Plasma widget
// (identical copy in plasmoid/…/contents/ui/; kde/tools/test.sh checks that).
// Presentation only: every value is validated and written by the daemon.

import QtQuick
import org.kde.plasma.workspace.dbus as DBus

QtObject {
    id: client

    readonly property string service: "org.kde.proximitylockd"
    readonly property string path: "/org/kde/proximitylockd"
    readonly property string settingsIface: "org.kde.proximitylockd.Settings1"
    readonly property string statusIface: "org.kde.proximitylockd.Status1"

    readonly property bool running: watcher.registered

    // Live Status1 properties, normalised to plain JS values. The module
    // delivers strings and numbers from GetAll/replies wrapped as {value: …}
    // but booleans and later signal values plain: never compare raw values.
    readonly property var raw: statusProps.properties
    readonly property string state: running ? String(unwrap(raw.State) ?? "") : ""
    readonly property string lockReason: String(unwrap(raw.LockReason) ?? "")
    readonly property string message: String(unwrap(raw.Message) ?? "")
    readonly property bool available: unwrap(raw.Available) === true
    readonly property string sourceReason: String(unwrap(raw.SourceReason) ?? "")
    readonly property string deviceName: String(unwrap(raw.DeviceName) ?? "")
    readonly property bool hasEstimate: running && unwrap(raw.HasEstimate) === true
    readonly property real rssi: Number(unwrap(raw.Rssi) ?? 0)
    readonly property real distance: Number(unwrap(raw.Distance) ?? 0)
    readonly property bool enabled: running && unwrap(raw.Enabled) === true
    readonly property real lockDistance: Number(unwrap(raw.LockDistance) ?? 0)
    readonly property real armDistance: Number(unwrap(raw.ArmDistance) ?? 0)
    readonly property string lastLockError: String(unwrap(raw.LastLockError) ?? "")
    readonly property string configError: String(unwrap(raw.ConfigError) ?? "")

    // Recursively turns {value: x} wrappers into plain values.
    function unwrap(v) {
        if (v === null || v === undefined || typeof v !== "object") return v;
        if (Array.isArray(v)) return v.map(unwrap);
        const keys = Object.keys(v);
        if (keys.length === 1 && keys[0] === "value") return unwrap(v.value);
        if (keys.length > 0 && keys.every(k => /^[0-9]+$/.test(k))) return keys.map(k => unwrap(v[k]));
        const out = {};
        for (const k of keys) out[k] = unwrap(v[k]);
        return out;
    }

    // Value types of the Settings1 keys; the daemon rejects anything else.
    readonly property var intKeys: ["LockDelay", "SignalLossTimeout", "RssiAtOneMeter"]
    readonly property var doubleKeys: ["LockDistance", "Hysteresis", "PathLossExponent"]

    property DBus.DBusServiceWatcher watcher: DBus.DBusServiceWatcher {
        busType: DBus.BusType.Session
        watchedService: client.service
    }

    property DBus.Properties statusProps: DBus.Properties {
        busType: DBus.BusType.Session
        service: client.service
        path: client.path
        iface: client.statusIface
    }

    onRunningChanged: if (running) statusProps.updateAll()

    // Any call to the bus name starts the daemon through D-Bus activation
    // (org.kde.proximitylockd.service → its systemd user unit).
    function activate() {
        call(DBus.SessionBus, { service: client.service, path: client.path,
                                iface: "org.freedesktop.DBus.Peer", member: "Ping",
                                arguments: [], signature: "" }, () => {}, () => {});
    }

    function call(bus, message, onOk, onError) {
        bus.asyncCall(message, reply => {
            if (reply.isError) {
                if (onError) onError(reply.error.message || reply.error.name);
            } else if (onOk) {
                onOk(unwrap(reply.value));
            }
        }, reply => {
            if (onError) onError(reply && reply.error ? (reply.error.message || reply.error.name) : "D-Bus call failed");
        });
    }

    function callDaemon(iface, member, args, signature, onOk, onError) {
        call(DBus.SessionBus, {
            service: client.service, path: client.path, iface: iface, member: member,
            arguments: args, signature: signature
        }, onOk, onError);
    }

    function getSettings(onOk, onError) { callDaemon(settingsIface, "GetSettings", [], "", onOk, onError); }
    function getDefaults(onOk, onError) { callDaemon(settingsIface, "GetDefaults", [], "", onOk, onError); }
    function getLimits(onOk, onError) { callDaemon(settingsIface, "GetLimits", [], "", onOk, onError); }
    function calibrate(onOk, onError) { callDaemon(settingsIface, "UseCurrentSignalAsReference", [], "", onOk, onError); }
    function reload(onOk, onError) { callDaemon(statusIface, "ReloadConfiguration", [], "", onOk, onError); }

    // List of {address, name}; names come sanitised from the daemon and must
    // still be shown as plain text.
    function listDevices(onOk, onError) {
        callDaemon(settingsIface, "ListPairedDevices", [], "", value => {
            const out = [];
            for (const d of (value || [])) out.push({ address: String(d[0]), name: String(d[1]) });
            onOk(out);
        }, onError);
    }

    // values: plain JS object with any subset of the Settings1 keys.
    function setSettings(values, onOk, onError) {
        const typed = {};
        for (const key in values) {
            const v = values[key];
            if (intKeys.indexOf(key) >= 0) typed[key] = new DBus.int32(Math.round(Number(v)));
            else if (doubleKeys.indexOf(key) >= 0) typed[key] = new DBus.double(Number(v));
            else if (key === "Enabled") typed[key] = new DBus.bool(Boolean(v));
            else typed[key] = new DBus.string(String(v));
        }
        // The module expects the whole input signature as a struct: "(a{sv})".
        // Without it, the call is sent with an empty body.
        callDaemon(settingsIface, "SetSettings", [typed], "(a{sv})", onOk, onError);
    }

    // Enable and start the systemd user unit (user manager, no privileges).
    function startService(onOk, onError) {
        const systemd = { service: "org.freedesktop.systemd1", path: "/org/freedesktop/systemd1",
                          iface: "org.freedesktop.systemd1.Manager" };
        call(DBus.SessionBus, Object.assign({ member: "EnableUnitFiles", signature: "(asbb)",
                arguments: [["proximitylockd.service"], false, false] }, systemd), () => {
            call(DBus.SessionBus, Object.assign({ member: "StartUnit", signature: "(ss)",
                    arguments: ["proximitylockd.service", "replace"] }, systemd), onOk, onError);
        }, onError);
    }

    function stateText(state) {
        switch (state) {
        case "Disabled": return i18nd("kcm_proximitylockd", "Off");
        case "WaitingForPresence": return i18nd("kcm_proximitylockd", "Waiting for the device to come close");
        case "Present": return i18nd("kcm_proximitylockd", "Active — device nearby");
        case "Departing": return i18nd("kcm_proximitylockd", "Device moving away — about to lock");
        case "Locking": return i18nd("kcm_proximitylockd", "Locking the session");
        case "Locked": return i18nd("kcm_proximitylockd", "Session locked");
        }
        return i18nd("kcm_proximitylockd", "Not running");
    }
}
