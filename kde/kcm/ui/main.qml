// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// System Settings › Security & Privacy › Proximity Lock.
// Edits a local copy of the settings; Apply sends them to proximitylockd,
// which validates and writes them. Live values come from Status1 properties.

import QtQuick
import QtQuick.Controls as QQC2
import QtQuick.Layouts

import org.kde.kirigami as Kirigami
import org.kde.kcmutils as KCM

KCM.SimpleKCM {
    id: root

    property var form: ({})          // settings being edited (Settings1 keys)
    property var limits: ({})        // key → [min, max]
    property var devices: []         // [{address, name}]
    property string errorText: ""
    property string infoText: ""

    readonly property bool running: client.running

    DaemonClient { id: client }

    function limit(key, index, fallback) {
        const l = limits[key];
        return l ? Number(l[index]) : fallback;
    }

    function setField(key, value) {
        if (form[key] === value) return;
        const f = Object.assign({}, form);
        f[key] = value;
        form = f;
        kcm.needsSave = true;
    }

    // Limits and the device list; safe to refresh at any time.
    function loadMeta() {
        if (!running) return;
        client.getLimits(v => { limits = v || {}; }, e => { errorText = e; });
        client.listDevices(v => { devices = v; }, e => { devices = []; });
    }

    function load() {
        if (!running) return;
        errorText = "";
        loadMeta();
        client.getSettings(v => { form = v || {}; kcm.needsSave = false; }, e => { errorText = e; });
    }

    Component.onCompleted: {
        if (!running) client.activate();
        load();
    }
    // A daemon (re)start must not discard edits that are not applied yet.
    onRunningChanged: kcm.needsSave ? loadMeta() : load()

    // Changes made elsewhere (widget switch, another client): follow them
    // unless the user has unsaved edits here.
    Connections {
        target: client
        function onEnabledChanged() { if (!kcm.needsSave) root.load(); }
        function onLockDistanceChanged() { if (!kcm.needsSave) root.load(); }
    }

    Connections {
        target: kcm
        function onLoadRequested() { root.load(); }
        function onDefaultsRequested() {
            client.getDefaults(v => {
                const f = Object.assign({}, v);
                f.DeviceAddress = root.form.DeviceAddress || "";   // keep the chosen device
                f.Enabled = root.form.Enabled === true;
                root.form = f;
                kcm.needsSave = true;
            }, e => { root.errorText = e; });
        }
        function onSaveRequested() {
            root.errorText = "";
            client.setSettings(root.form, () => { root.infoText = ""; root.load(); },
                               e => { root.errorText = e; kcm.needsSave = true; });
        }
    }

    // ---- device list model (plain text only) ----
    readonly property var deviceChoices: {
        const list = devices.map(d => ({ address: d.address, label: d.name ? d.name + " (" + d.address + ")" : d.address }));
        const current = form.DeviceAddress || "";
        if (current !== "" && !list.some(d => d.address === current)) {
            list.unshift({ address: current, label: i18n("Unknown or unpaired device (%1)", current) });
        }
        list.unshift({ address: "", label: i18n("No device selected") });
        return list;
    }

    header: ColumnLayout {
        spacing: 0
        Kirigami.InlineMessage {
            Layout.fillWidth: true
            visible: !root.running
            type: Kirigami.MessageType.Warning
            text: i18n("The proximity lock service is not running and could not be started automatically.")
            actions: [
                Kirigami.Action {
                    text: i18n("Start and enable service")
                    icon.name: "media-playback-start"
                    onTriggered: client.startService(() => {}, e => { root.errorText = e; })
                }
            ]
        }
        Kirigami.InlineMessage {
            Layout.fillWidth: true
            visible: root.errorText !== ""
            type: Kirigami.MessageType.Error
            text: root.errorText
        }
        Kirigami.InlineMessage {
            Layout.fillWidth: true
            visible: client.configError !== ""
            type: Kirigami.MessageType.Error
            text: i18n("Configuration error: %1", client.configError)
        }
        Kirigami.InlineMessage {
            Layout.fillWidth: true
            visible: client.lastLockError !== ""
            type: Kirigami.MessageType.Error
            text: i18n("Could not lock the session: %1", client.lastLockError)
        }
        Kirigami.InlineMessage {
            Layout.fillWidth: true
            visible: root.infoText !== ""
            type: Kirigami.MessageType.Positive
            text: root.infoText
        }
    }

    Kirigami.FormLayout {
        enabled: root.running

        QQC2.CheckBox {
            Kirigami.FormData.label: i18n("Proximity lock:")
            text: i18n("Lock the screen when the device moves away")
            checked: root.form.Enabled === true
            onToggled: root.setField("Enabled", checked)
        }

        QQC2.ComboBox {
            id: deviceBox
            Kirigami.FormData.label: i18n("Device:")
            Layout.preferredWidth: Kirigami.Units.gridUnit * 18
            model: root.deviceChoices
            textRole: "label"
            valueRole: "address"
            currentIndex: Math.max(0, root.deviceChoices.findIndex(d => d.address === (root.form.DeviceAddress || "")))
            onActivated: root.setField("DeviceAddress", currentValue)
            // Device names are remote controlled: the list entries are plain text
            // (delegate below). The closed box is painted by the desktop style
            // as plain text; do not replace contentItem (Breeze expects a
            // TextField there and the popup breaks otherwise).
            delegate: QQC2.ItemDelegate {
                required property var modelData
                required property int index
                width: deviceBox.width
                highlighted: deviceBox.highlightedIndex === index
                contentItem: QQC2.Label { text: modelData.label; textFormat: Text.PlainText; elide: Text.ElideRight }
            }
        }
        QQC2.Label {
            visible: root.devices.length === 0
            text: i18n("Pair the device in the Bluetooth settings first. Only paired devices can be used.")
            wrapMode: Text.WordWrap
            Layout.maximumWidth: Kirigami.Units.gridUnit * 22
        }

        Kirigami.Separator { Kirigami.FormData.isSection: true; Kirigami.FormData.label: i18n("When to lock") }

        DecimalSpinBox {
            Kirigami.FormData.label: i18n("Lock beyond:")
            realFrom: root.limit("LockDistance", 0, 0.5); realTo: root.limit("LockDistance", 1, 30)
            realValue: Number(root.form.LockDistance || 3)
            suffix: " m"
            onRealValueModified: v => root.setField("LockDistance", v)
        }
        DecimalSpinBox {
            Kirigami.FormData.label: i18n("Re-arm when closer by:")
            realFrom: root.limit("Hysteresis", 0, 0.1); realTo: root.limit("Hysteresis", 1, 10)
            realValue: Number(root.form.Hysteresis || 1)
            suffix: " m"
            onRealValueModified: v => root.setField("Hysteresis", v)
        }
        QQC2.SpinBox {
            Kirigami.FormData.label: i18n("Lock after:")
            from: root.limit("LockDelay", 0, 2); to: root.limit("LockDelay", 1, 300)
            value: Number(root.form.LockDelay || 10)
            textFromValue: v => i18np("%1 second", "%1 seconds", v)
            valueFromText: t => parseInt(t)
            onValueModified: root.setField("LockDelay", value)
        }
        QQC2.SpinBox {
            Kirigami.FormData.label: i18n("Lock when no signal for:")
            from: root.limit("SignalLossTimeout", 0, 5); to: root.limit("SignalLossTimeout", 1, 600)
            value: Number(root.form.SignalLossTimeout || 30)
            textFromValue: v => i18np("%1 second", "%1 seconds", v)
            valueFromText: t => parseInt(t)
            onValueModified: root.setField("SignalLossTimeout", value)
        }

        Kirigami.Separator { Kirigami.FormData.isSection: true; Kirigami.FormData.label: i18n("Calibration") }

        QQC2.SpinBox {
            Kirigami.FormData.label: i18n("Signal at 1 m:")
            from: root.limit("RssiAtOneMeter", 0, -100); to: root.limit("RssiAtOneMeter", 1, -20)
            value: Number(root.form.RssiAtOneMeter || -60)
            textFromValue: v => i18n("%1 dBm", v)
            valueFromText: t => parseInt(t)
            onValueModified: root.setField("RssiAtOneMeter", value)
        }
        DecimalSpinBox {
            Kirigami.FormData.label: i18n("Environment factor:")
            realFrom: root.limit("PathLossExponent", 0, 1.5); realTo: root.limit("PathLossExponent", 1, 5)
            realValue: Number(root.form.PathLossExponent || 2.5)
            onRealValueModified: v => root.setField("PathLossExponent", v)
        }
        QQC2.Button {
            text: i18n("Device is 1 m away now — use current signal")
            icon.name: "measure"
            enabled: client.hasEstimate && !kcm.needsSave
            onClicked: client.calibrate(p0 => {
                root.infoText = i18n("Calibrated: %1 dBm at 1 m.", p0);
                root.load();
            }, e => { root.errorText = e; })
        }
        QQC2.Label {
            text: i18n("Save other changes first, keep the device still, then calibrate. 2 = open space, 3–4 = rooms with obstacles.")
            wrapMode: Text.WordWrap
            font: Kirigami.Theme.smallFont
            Layout.maximumWidth: Kirigami.Units.gridUnit * 22
        }

        Kirigami.Separator { Kirigami.FormData.isSection: true; Kirigami.FormData.label: i18n("Live status") }

        QQC2.Label {
            Kirigami.FormData.label: i18n("State:")
            text: client.stateText(client.state)
            textFormat: Text.PlainText
        }
        QQC2.Label {
            Kirigami.FormData.label: i18n("Estimated distance:")
            text: client.hasEstimate ? i18n("%1 m (signal %2 dBm)", client.distance.toFixed(1), client.rssi.toFixed(0)) : i18n("no signal")
        }
        QQC2.ProgressBar {
            Kirigami.FormData.label: i18n("Distance to lock:")
            visible: client.enabled
            Layout.preferredWidth: Kirigami.Units.gridUnit * 14
            from: 0; to: Math.max(client.lockDistance, 0.1)
            value: client.hasEstimate ? Math.min(client.distance, to) : to
        }
        QQC2.Label {
            Kirigami.FormData.label: i18n("Details:")
            text: client.message
            textFormat: Text.PlainText
            wrapMode: Text.WordWrap
            Layout.maximumWidth: Kirigami.Units.gridUnit * 22
        }
    }
}
