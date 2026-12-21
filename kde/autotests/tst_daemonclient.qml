// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Runs DaemonClient (the KCM's and widget's D-Bus layer) against the real
// proximitylockd and proximitysim (kde/tools/in-container.sh). Verifies the
// typed a{sv} encoding the daemon insists on, error paths and live properties.

import QtQuick
import QtTest
import "../kcm/ui"

TestCase {
    id: tc
    name: "DaemonClient"
    when: windowShown

    DaemonClient { id: client }

    property var result: undefined
    property string error: ""
    property bool done: false

    function reset() { result = undefined; error = ""; done = false; }
    function ok(v) { result = v; done = true; }
    function fail(e) { error = String(e); done = true; }

    function initTestCase() {
        tryVerify(() => client.running, 10000, "daemon on the session bus");
    }

    function test_1_liveProperties() {
        // Strict comparisons on purpose: the module wraps some values as {value: …}.
        tryVerify(() => client.state === "Present", 10000, "armed via simulator");
        tryVerify(() => client.hasEstimate && Math.abs(client.distance - 1) < 0.5, 5000);
        verify(client.deviceName === "Simulated Watch", client.deviceName);
        verify(client.configError === "", "unchanged GetAll value not unwrapped: " + client.configError);
        verify(client.lockDistance === 3, "lockDistance " + client.lockDistance);
    }

    function test_2_listDevices() {
        reset(); client.listDevices(ok, fail); tryVerify(() => done, 5000);
        compare(error, "");
        compare(result.length, 1);
        verify(result[0].address === "AA:BB:CC:DD:EE:FF", JSON.stringify(result));
        verify(result[0].name === "Simulated Watch", JSON.stringify(result));
    }

    function test_3_setSettingsTyped() {
        // Integral numbers for double keys must still go out as doubles.
        reset();
        client.setSettings({ Enabled: true, DeviceAddress: "aa:bb:cc:dd:ee:ff", LockDistance: 4, Hysteresis: 1,
                             LockDelay: 3, SignalLossTimeout: 6, RssiAtOneMeter: -60, PathLossExponent: 2 }, ok, fail);
        tryVerify(() => done, 5000);
        compare(error, "");
        reset(); client.getSettings(ok, fail); tryVerify(() => done, 5000);
        verify(result.DeviceAddress === "AA:BB:CC:DD:EE:FF", JSON.stringify(result));
        verify(result.LockDistance === 4 && result.LockDelay === 3 && result.Enabled === true, JSON.stringify(result));
        tryVerify(() => client.lockDistance === 4, 5000, "Status1 follows the new settings");
    }

    function test_4_rejected() {
        reset(); client.setSettings({ LockDistance: 99 }, ok, fail); tryVerify(() => done, 5000);
        verify(error.indexOf("LockDistance") >= 0, error);
        reset(); client.setSettings({ DeviceAddress: "nonsense" }, ok, fail); tryVerify(() => done, 5000);
        verify(error !== "", "bad address accepted");
        reset(); client.getSettings(ok, fail); tryVerify(() => done, 5000);
        verify(result.LockDistance === 4, "rejected update changed the file");
    }

    function test_5_limitsAndDefaults() {
        reset(); client.getLimits(ok, fail); tryVerify(() => done, 5000);
        verify(result.LockDistance[0] === 0.5 && result.LockDistance[1] === 30, JSON.stringify(result.LockDistance));
        reset(); client.getDefaults(ok, fail); tryVerify(() => done, 5000);
        verify(result.LockDistance === 3 && result.DeviceAddress === "", JSON.stringify(result));
    }

    function test_6_calibrate() {
        reset(); client.calibrate(ok, fail); tryVerify(() => done, 5000);
        compare(error, "");
        verify(typeof result === "number" && result <= -55 && result >= -65, "calibrated " + JSON.stringify(result));
    }

    function test_7_disable() {
        reset(); client.setSettings({ Enabled: false }, ok, fail); tryVerify(() => done, 5000);
        compare(error, "");
        tryVerify(() => client.state === "Disabled", 5000);
        verify(client.enabled === false);
    }
}
