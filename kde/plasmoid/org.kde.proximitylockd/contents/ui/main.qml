// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// System tray widget: state icon, estimated distance, on/off switch and a link
// to the settings page. Pure QML; the system tray loads it automatically while
// org.kde.proximitylockd is on the session bus (X-Plasma-DBusActivationService).

import QtQuick
import QtQuick.Layouts

import org.kde.plasma.plasmoid
import org.kde.plasma.core as PlasmaCore
import org.kde.plasma.components as PlasmaComponents3
import org.kde.plasma.extras as PlasmaExtras
import org.kde.kirigami as Kirigami
import org.kde.kcmutils as KCMUtils

PlasmoidItem {
    id: root

    DaemonClient { id: client }

    readonly property string state: client.state
    readonly property bool armed: state === "Present" || state === "Departing"
    property string errorText: ""
    readonly property bool inTray: (Plasmoid.containmentDisplayHints & PlasmaCore.Types.ContainmentDrawsPlasmoidHeading) !== 0

    function distanceText() {
        return client.hasEstimate ? i18n("%1 m", client.distance.toFixed(1)) : i18n("no signal");
    }

    Plasmoid.icon: {
        switch (state) {
        case "Present": return "security-high";
        case "Departing": return "security-medium";
        case "Locking":
        case "Locked": return "security-low";
        }
        return "system-lock-screen";
    }
    // Shown in the tray while armed or about to lock; otherwise in the overflow.
    Plasmoid.status: armed || state === "Locking" ? PlasmaCore.Types.ActiveStatus : PlasmaCore.Types.PassiveStatus

    toolTipMainText: i18n("Proximity Lock")
    toolTipSubText: client.running
        ? client.stateText(state) + (client.hasEstimate ? " — " + distanceText() : "")
        : i18n("Service not running")
    toolTipTextFormat: Text.PlainText

    // The applet's own "Configure…" opens the System Settings page instead of
    // an applet configuration dialog (one configure button in the tray).
    PlasmaCore.Action {
        id: configureAction
        text: i18n("Configure Proximity Lock…")
        icon.name: "configure"
        onTriggered: KCMUtils.KCMLauncher.openSystemSettings("kcm_proximitylockd")
    }
    Component.onCompleted: Plasmoid.setInternalAction("configure", configureAction)

    fullRepresentation: PlasmaExtras.Representation {
        Layout.minimumWidth: Kirigami.Units.gridUnit * 18
        Layout.minimumHeight: Kirigami.Units.gridUnit * 14
        Layout.preferredWidth: Kirigami.Units.gridUnit * 20
        Layout.preferredHeight: Kirigami.Units.gridUnit * 18
        collapseMarginsHint: true

        header: PlasmaExtras.PlasmoidHeading {
            RowLayout {
                anchors.fill: parent
                PlasmaExtras.Heading {
                    Layout.fillWidth: true
                    level: 1
                    text: i18n("Proximity Lock")
                    // The system tray draws its own heading with the title.
                    opacity: root.inTray ? 0 : 1
                }
                PlasmaComponents3.Switch {
                    id: enabledSwitch
                    enabled: client.running
                    checked: client.enabled
                    text: checked ? i18n("On") : i18n("Off")
                    onToggled: client.setSettings({ Enabled: checked }, () => { root.errorText = ""; },
                        e => { root.errorText = e; enabledSwitch.checked = Qt.binding(() => client.enabled); })
                }
            }
        }

        ColumnLayout {
            anchors.fill: parent
            anchors.margins: Kirigami.Units.largeSpacing
            spacing: Kirigami.Units.smallSpacing

            PlasmaExtras.PlaceholderMessage {
                Layout.fillWidth: true
                visible: !client.running
                iconName: "system-lock-screen"
                text: i18n("The proximity lock service is not running")
                helpfulAction: Kirigami.Action {
                    text: i18n("Start service")
                    icon.name: "media-playback-start"
                    onTriggered: client.startService(() => {}, e => { root.errorText = e; })
                }
            }

            ColumnLayout {
                Layout.fillWidth: true
                visible: client.running
                spacing: Kirigami.Units.smallSpacing

                Kirigami.Icon {
                    Layout.alignment: Qt.AlignHCenter
                    Layout.preferredWidth: Kirigami.Units.iconSizes.huge
                    Layout.preferredHeight: Kirigami.Units.iconSizes.huge
                    source: Plasmoid.icon
                }
                PlasmaExtras.Heading {
                    Layout.alignment: Qt.AlignHCenter
                    level: 2
                    text: root.distanceText()
                    visible: client.enabled
                }
                PlasmaComponents3.ProgressBar {
                    Layout.fillWidth: true
                    visible: client.enabled
                    from: 0; to: Math.max(client.lockDistance, 0.1)
                    value: client.hasEstimate ? Math.min(client.distance, to) : to
                }
                PlasmaComponents3.Label {
                    Layout.fillWidth: true
                    horizontalAlignment: Text.AlignHCenter
                    text: client.stateText(root.state)
                    textFormat: Text.PlainText
                    wrapMode: Text.WordWrap
                }
                PlasmaComponents3.Label {
                    Layout.fillWidth: true
                    horizontalAlignment: Text.AlignHCenter
                    // Device names are remote controlled: plain text only.
                    text: client.deviceName !== "" ? i18n("Device: %1", client.deviceName) : ""
                    textFormat: Text.PlainText
                    elide: Text.ElideRight
                    visible: text !== ""
                    opacity: 0.7
                }
                PlasmaComponents3.Label {
                    Layout.fillWidth: true
                    horizontalAlignment: Text.AlignHCenter
                    text: client.message
                    textFormat: Text.PlainText
                    wrapMode: Text.WordWrap
                    opacity: 0.7
                }
            }

            PlasmaComponents3.Label {
                Layout.fillWidth: true
                visible: root.errorText !== ""
                text: root.errorText
                textFormat: Text.PlainText
                wrapMode: Text.WordWrap
                color: Kirigami.Theme.negativeTextColor
            }

            Item { Layout.fillHeight: true }

            PlasmaComponents3.Button {
                Layout.alignment: Qt.AlignRight
                text: i18n("Configure…")
                icon.name: "configure"
                onClicked: KCMUtils.KCMLauncher.openSystemSettings("kcm_proximitylockd")
            }
        }
    }
}
