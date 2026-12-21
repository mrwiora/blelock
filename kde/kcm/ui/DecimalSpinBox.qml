// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// SpinBox with one decimal (QQC2.SpinBox is integer-only).

import QtQuick
import QtQuick.Controls as QQC2

QQC2.SpinBox {
    id: box

    property real realFrom: 0
    property real realTo: 1
    property real realValue: 0
    property string suffix: ""
    signal realValueModified(real value)

    readonly property int scale: 10

    from: Math.round(realFrom * scale)
    to: Math.round(realTo * scale)
    stepSize: 1
    editable: true
    value: Math.round(realValue * scale)

    validator: DoubleValidator {
        bottom: box.realFrom
        top: box.realTo
        decimals: 1
        notation: DoubleValidator.StandardNotation
    }
    textFromValue: (v, locale) => Number(v / scale).toLocaleString(locale, "f", 1) + suffix
    valueFromText: (text, locale) => Math.round(Number.fromLocaleString(locale, text.replace(suffix, "").trim()) * scale)
    onValueModified: realValueModified(value / scale)
}
