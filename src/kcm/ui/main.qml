// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

import QtQuick
import QtQuick.Controls as QQC2
import QtQuick.Layouts

import org.kde.kirigami as Kirigami
import org.kde.kcmutils as KCM

KCM.SimpleKCM {
    id: root

    readonly property var settings: kcm.settings
    readonly property bool monitoring: kcm.daemonReachable && kcm.monitorState !== "" && kcm.monitorState !== "Disabled"

    function stateText(state) {
        switch (state) {
        case "Disabled": return i18nc("@info:status", "Inactive");
        case "WaitingForPresence": return i18nc("@info:status", "Waiting for the device to come close");
        case "Present": return i18nc("@info:status", "Active — device nearby");
        case "Departing": return i18nc("@info:status", "Device is moving away — about to lock");
        case "Locking": return i18nc("@info:status", "Locking the session");
        case "Locked": return i18nc("@info:status", "Session locked");
        }
        return i18nc("@info:status", "Unknown");
    }

    header: ColumnLayout {
        spacing: 0

        Kirigami.InlineMessage {
            Layout.fillWidth: true
            visible: !kcm.bluetoothOperational
            type: Kirigami.MessageType.Warning
            text: i18nc("@info", "Bluetooth is turned off or not available.")
        }
        Kirigami.InlineMessage {
            Layout.fillWidth: true
            visible: kcm.statusMessage !== ""
            type: Kirigami.MessageType.Error
            text: kcm.statusMessage
        }
        Kirigami.InlineMessage {
            Layout.fillWidth: true
            visible: !kcm.daemonReachable && root.settings.enabled
            type: Kirigami.MessageType.Information
            text: i18nc("@info", "The background service is not running yet. It is started when you apply the settings.")
        }
    }

    Kirigami.FormLayout {
        QQC2.CheckBox {
            Kirigami.FormData.label: i18nc("@label", "Proximity lock:")
            text: i18nc("@option:check", "Lock the screen when the device moves away")
            checked: root.settings.enabled
            onToggled: root.settings.enabled = checked

            KCM.SettingStateBinding {
                configObject: root.settings
                settingName: "Enabled"
            }
        }

        QQC2.ComboBox {
            id: deviceCombo
            Kirigami.FormData.label: i18nc("@label:listbox", "Device:")
            Layout.minimumWidth: Kirigami.Units.gridUnit * 16
            model: kcm.devices
            textRole: "name"
            valueRole: "address"
            displayText: currentIndex >= 0 ? currentText
                       : (root.settings.deviceAddress !== "" ? root.settings.deviceAddress : i18nc("@item:inlistbox", "Select a paired device"))
            currentIndex: indexOfValue(root.settings.deviceAddress)
            onActivated: root.settings.deviceAddress = currentValue
            delegate: QQC2.ItemDelegate {
                required property var modelData
                required property int index
                width: ListView.view ? ListView.view.width : implicitWidth
                highlighted: deviceCombo.highlightedIndex === index
                contentItem: QQC2.Label {
                    text: i18nc("@item:inlistbox device name (address)", "%1 (%2)", modelData.name, modelData.address)
                    textFormat: Text.PlainText
                    elide: Text.ElideRight
                }
            }

            KCM.SettingStateBinding {
                configObject: root.settings
                settingName: "DeviceAddress"
                extraEnabledConditions: root.settings.enabled
            }
        }
        QQC2.Label {
            Layout.maximumWidth: Kirigami.Units.gridUnit * 22
            wrapMode: Text.Wrap
            font: Kirigami.Theme.smallFont
            visible: kcm.devices.length === 0
            text: i18nc("@info", "No paired devices. Pair a Bluetooth Low Energy device (phone, watch, tag) in the Bluetooth settings first.")
        }

        Kirigami.Separator {
            Kirigami.FormData.isSection: true
            Kirigami.FormData.label: i18nc("@title:group", "Thresholds")
        }

        QQC2.SpinBox {
            Kirigami.FormData.label: i18nc("@label:spinbox", "Lock at distance:")
            from: 5; to: 300; stepSize: 5
            value: Math.round(root.settings.lockDistance * 10)
            textFromValue: (v, locale) => i18nc("@item:valuesuffix distance in metres", "%1 m", Number(v / 10).toLocaleString(locale, 'f', 1))
            valueFromText: (text, locale) => Math.round(Number.fromLocaleString(locale, text.replace(/[^0-9.,-]/g, "")) * 10)
            onValueModified: root.settings.lockDistance = value / 10

            KCM.SettingStateBinding {
                configObject: root.settings
                settingName: "LockDistance"
                extraEnabledConditions: root.settings.enabled
            }
        }

        QQC2.SpinBox {
            Kirigami.FormData.label: i18nc("@label:spinbox", "Lock after:")
            from: 2; to: 300
            value: root.settings.lockDelay
            textFromValue: (v, locale) => i18ncp("@item:valuesuffix", "%1 second", "%1 seconds", v)
            valueFromText: (text, locale) => parseInt(text)
            onValueModified: root.settings.lockDelay = value

            KCM.SettingStateBinding {
                configObject: root.settings
                settingName: "LockDelay"
                extraEnabledConditions: root.settings.enabled
            }
        }

        QQC2.SpinBox {
            Kirigami.FormData.label: i18nc("@label:spinbox", "Lock when no signal for:")
            from: 5; to: 600
            value: root.settings.signalLossTimeout
            textFromValue: (v, locale) => i18ncp("@item:valuesuffix", "%1 second", "%1 seconds", v)
            valueFromText: (text, locale) => parseInt(text)
            onValueModified: root.settings.signalLossTimeout = value

            KCM.SettingStateBinding {
                configObject: root.settings
                settingName: "SignalLossTimeout"
                extraEnabledConditions: root.settings.enabled
            }
        }

        QQC2.SpinBox {
            Kirigami.FormData.label: i18nc("@label:spinbox", "Hysteresis:")
            from: 1; to: 100
            value: Math.round(root.settings.hysteresis * 10)
            textFromValue: (v, locale) => i18nc("@item:valuesuffix distance in metres", "%1 m", Number(v / 10).toLocaleString(locale, 'f', 1))
            valueFromText: (text, locale) => Math.round(Number.fromLocaleString(locale, text.replace(/[^0-9.,-]/g, "")) * 10)
            onValueModified: root.settings.hysteresis = value / 10

            KCM.SettingStateBinding {
                configObject: root.settings
                settingName: "Hysteresis"
                extraEnabledConditions: root.settings.enabled
            }
        }

        Kirigami.Separator {
            Kirigami.FormData.isSection: true
            Kirigami.FormData.label: i18nc("@title:group", "Calibration")
        }

        QQC2.SpinBox {
            Kirigami.FormData.label: i18nc("@label:spinbox", "Signal at 1 m:")
            from: -100; to: -20
            value: root.settings.rssiAtOneMeter
            textFromValue: (v, locale) => i18nc("@item:valuesuffix signal strength", "%1 dBm", v)
            valueFromText: (text, locale) => parseInt(text)
            onValueModified: root.settings.rssiAtOneMeter = value

            KCM.SettingStateBinding {
                configObject: root.settings
                settingName: "RssiAtOneMeter"
                extraEnabledConditions: root.settings.enabled
            }
        }

        QQC2.SpinBox {
            Kirigami.FormData.label: i18nc("@label:spinbox", "Environment factor:")
            from: 15; to: 50
            value: Math.round(root.settings.pathLossExponent * 10)
            textFromValue: (v, locale) => Number(v / 10).toLocaleString(locale, 'f', 1)
            valueFromText: (text, locale) => Math.round(Number.fromLocaleString(locale, text) * 10)
            onValueModified: root.settings.pathLossExponent = value / 10

            KCM.SettingStateBinding {
                configObject: root.settings
                settingName: "PathLossExponent"
                extraEnabledConditions: root.settings.enabled
            }
        }
        QQC2.Label {
            Layout.maximumWidth: Kirigami.Units.gridUnit * 22
            wrapMode: Text.Wrap
            font: Kirigami.Theme.smallFont
            text: i18nc("@info", "2.0 for open space, 3.0–4.0 for rooms with walls and furniture.")
        }

        QQC2.Button {
            text: i18nc("@action:button", "Use Current Signal as 1 m Reference")
            icon.name: "measure"
            enabled: root.monitoring && kcm.rssi !== 0
            onClicked: kcm.useCurrentSignalAsReference()
            QQC2.ToolTip.visible: hovered
            QQC2.ToolTip.text: i18nc("@info:tooltip", "Hold the device at a distance of one metre from the computer for a few seconds, then press this button.")
        }

        Kirigami.Separator {
            Kirigami.FormData.isSection: true
            Kirigami.FormData.label: i18nc("@title:group", "Live Status")
        }

        QQC2.Label {
            Kirigami.FormData.label: i18nc("@label", "State:")
            text: kcm.daemonReachable ? root.stateText(kcm.monitorState) : i18nc("@info:status", "Service not running")
        }
        QQC2.Label {
            Kirigami.FormData.label: i18nc("@label", "Signal:")
            text: kcm.rssi !== 0 ? i18nc("@info signal strength", "%1 dBm", kcm.rssi) : "–"
        }
        QQC2.Label {
            Kirigami.FormData.label: i18nc("@label", "Estimated distance:")
            text: kcm.distance >= 0 ? i18nc("@info distance in metres", "%1 m", Number(kcm.distance).toLocaleString(Qt.locale(), 'f', 1)) : "–"
        }
        QQC2.Label {
            Layout.maximumWidth: Kirigami.Units.gridUnit * 22
            wrapMode: Text.Wrap
            font: Kirigami.Theme.smallFont
            text: i18nc("@info", "The distance is estimated from the radio signal and can be off by several metres. The session is only ever locked, never unlocked, by this feature.")
        }
    }
}
