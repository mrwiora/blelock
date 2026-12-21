// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Test double for bluetoothd (org.bluez on the "system" bus) and kscreenlocker
// (org.freedesktop.ScreenSaver on the session bus), plus a control interface
// the integration test uses to script scenarios. Only ever run on private
// buses (see run-with-private-buses.sh).
//
// BlueZ behaviour reproduced (bluez src/adapter.c, src/device.c):
//  - RSSI property changes are emitted only when the value changes,
//  - RSSI reports only while some client runs discovery,
//  - when the last discovery client stops, RSSI is invalidated (set to 0),
//  - discovery sessions and filters are tracked per D-Bus sender.

#include <QCoreApplication>
#include <QDBusAbstractAdaptor>
#include <QDBusConnection>
#include <QDBusContext>
#include <QDBusMessage>
#include <QDBusMetaType>
#include <QDBusObjectPath>
#include <QDBusVirtualObject>
#include <QTimer>

#include <iterator>

using PropertyMap = QMap<QString, QVariantMap>; // interface -> properties
using ManagedObjects = QMap<QDBusObjectPath, PropertyMap>;
Q_DECLARE_METATYPE(PropertyMap)
Q_DECLARE_METATYPE(ManagedObjects)

namespace
{
const QString adapterPath = QStringLiteral("/org/bluez/hci0");
const QString devicePath = QStringLiteral("/org/bluez/hci0/dev_AA_BB_CC_DD_EE_FF");
const QString adapterIface = QStringLiteral("org.bluez.Adapter1");
const QString deviceIface = QStringLiteral("org.bluez.Device1");
const QString propsIface = QStringLiteral("org.freedesktop.DBus.Properties");
const QString objMgrIface = QStringLiteral("org.freedesktop.DBus.ObjectManager");
}

class FakeBluez : public QDBusVirtualObject
{
    Q_OBJECT
public:
    explicit FakeBluez(QDBusConnection bus)
        : m_bus(bus)
    {
        m_advertTimer.setInterval(100);
        connect(&m_advertTimer, &QTimer::timeout, this, [this] {
            // Real advertisement RSSI jitters by a few dB from packet to packet.
            static constexpr int pattern[] = {0, 1, -1, 2, -2, 1, -1, 0};
            const int offset = pattern[m_advertIndex++ % std::size(pattern)] * m_advertJitter / 2;
            setDeviceRssi(qint16(m_advertRssi + offset));
        });
        reset();
    }

    void reset()
    {
        if (m_objects.contains(devicePath)) {
            removeDevice();
        }
        m_clients.clear();
        m_filters.clear();
        m_startCount = 0;
        m_advertTimer.stop();
        m_objects.clear();
        m_objects[QStringLiteral("/org/bluez")] = {
            {QStringLiteral("org.bluez.AgentManager1"), {}},
            {QStringLiteral("org.bluez.ProfileManager1"), {}},
        };
        m_objects[adapterPath] = {{adapterIface,
                                   {
                                       {QStringLiteral("Address"), QStringLiteral("00:11:22:33:44:55")},
                                       {QStringLiteral("AddressType"), QStringLiteral("public")},
                                       {QStringLiteral("Name"), QStringLiteral("fake")},
                                       {QStringLiteral("Alias"), QStringLiteral("fake")},
                                       {QStringLiteral("Class"), 0u},
                                       {QStringLiteral("Powered"), true},
                                       {QStringLiteral("Discoverable"), false},
                                       {QStringLiteral("DiscoverableTimeout"), 180u},
                                       {QStringLiteral("Pairable"), true},
                                       {QStringLiteral("PairableTimeout"), 0u},
                                       {QStringLiteral("Discovering"), false},
                                       {QStringLiteral("UUIDs"), QStringList()},
                                       {QStringLiteral("Modalias"), QString()},
                                   }}};
        addDevice(true);
    }

    void addDevice(bool paired)
    {
        const PropertyMap props{{deviceIface,
                                 {
                                     {QStringLiteral("Address"), QStringLiteral("AA:BB:CC:DD:EE:FF")},
                                     {QStringLiteral("AddressType"), QStringLiteral("public")},
                                     {QStringLiteral("Name"), QStringLiteral("Test Watch")},
                                     {QStringLiteral("Alias"), QStringLiteral("Test Watch")},
                                     {QStringLiteral("Icon"), QStringLiteral("watch")},
                                     {QStringLiteral("Paired"), paired},
                                     {QStringLiteral("Bonded"), paired},
                                     {QStringLiteral("Trusted"), false},
                                     {QStringLiteral("Blocked"), false},
                                     {QStringLiteral("Connected"), false},
                                     {QStringLiteral("LegacyPairing"), false},
                                     {QStringLiteral("Adapter"), QVariant::fromValue(QDBusObjectPath(adapterPath))},
                                     {QStringLiteral("UUIDs"), QStringList()},
                                 }}};
        m_objects[devicePath] = props;
        QDBusMessage signal = QDBusMessage::createSignal(QStringLiteral("/"), objMgrIface, QStringLiteral("InterfacesAdded"));
        signal << QVariant::fromValue(QDBusObjectPath(devicePath)) << QVariant::fromValue(props);
        m_bus.send(signal);
    }

    void removeDevice()
    {
        m_objects.remove(devicePath);
        QDBusMessage signal = QDBusMessage::createSignal(QStringLiteral("/"), objMgrIface, QStringLiteral("InterfacesRemoved"));
        signal << QVariant::fromValue(QDBusObjectPath(devicePath)) << QStringList{deviceIface};
        m_bus.send(signal);
    }

    void setProperty(const QString &path, const QString &iface, const QString &name, const QVariant &value)
    {
        if (!m_objects.contains(path)) {
            return;
        }
        QVariantMap &props = m_objects[path][iface];
        if (props.value(name) == value && props.contains(name)) {
            return;
        }
        props[name] = value;
        QDBusMessage signal = QDBusMessage::createSignal(path, propsIface, QStringLiteral("PropertiesChanged"));
        signal << iface << QVariantMap{{name, value}} << QStringList();
        m_bus.send(signal);
    }

    void invalidateRssi()
    {
        if (!m_objects.contains(devicePath) || !m_objects[devicePath][deviceIface].contains(QStringLiteral("RSSI"))) {
            return;
        }
        m_objects[devicePath][deviceIface].remove(QStringLiteral("RSSI"));
        QDBusMessage signal = QDBusMessage::createSignal(devicePath, propsIface, QStringLiteral("PropertiesChanged"));
        signal << deviceIface << QVariantMap() << QStringList{QStringLiteral("RSSI")};
        m_bus.send(signal);
    }

    void setDeviceRssi(qint16 rssi)
    {
        if (m_clients.isEmpty() || !isPowered()) {
            return; // nobody scanning: no reports
        }
        setProperty(devicePath, deviceIface, QStringLiteral("RSSI"), QVariant::fromValue(rssi));
    }

    void setAdvertising(bool on, qint16 rssi, int jitter)
    {
        m_advertRssi = rssi;
        m_advertJitter = jitter;
        if (on) {
            m_advertTimer.start();
            setDeviceRssi(rssi);
        } else {
            m_advertTimer.stop();
        }
    }

    void setPowered(bool powered)
    {
        setProperty(adapterPath, adapterIface, QStringLiteral("Powered"), powered);
        if (!powered) {
            m_clients.clear();
            updateDiscovering();
        }
    }

    bool isPowered() const
    {
        return m_objects.value(adapterPath).value(adapterIface).value(QStringLiteral("Powered")).toBool();
    }

    QSet<QString> m_clients;
    QMap<QString, QVariantMap> m_filters;
    int m_startCount = 0;

    // QDBusVirtualObject
    QString introspect(const QString &) const override
    {
        return {};
    }

    bool handleMessage(const QDBusMessage &message, const QDBusConnection &connection) override
    {
        const QString path = message.path();
        const QString iface = message.interface();
        const QString member = message.member();
        const auto reply = [&](const QVariantList &args = {}) {
            QDBusMessage r = message.createReply(args);
            connection.send(r);
            return true;
        };
        const auto error = [&](const QString &name, const QString &text) {
            connection.send(message.createErrorReply(name, text));
            return true;
        };

        if (path == QLatin1String("/") && iface == objMgrIface && member == QLatin1String("GetManagedObjects")) {
            ManagedObjects result;
            for (auto it = m_objects.cbegin(); it != m_objects.cend(); ++it) {
                result.insert(QDBusObjectPath(it.key()), it.value());
            }
            return reply({QVariant::fromValue(result)});
        }
        if (iface == propsIface && m_objects.contains(path)) {
            const QString target = message.arguments().value(0).toString();
            if (member == QLatin1String("GetAll")) {
                return reply({QVariant::fromValue(m_objects[path].value(target))});
            }
            if (member == QLatin1String("Get")) {
                const QString name = message.arguments().value(1).toString();
                const QVariantMap props = m_objects[path].value(target);
                if (!props.contains(name)) {
                    return error(QStringLiteral("org.freedesktop.DBus.Error.InvalidArgs"), QStringLiteral("No such property"));
                }
                return reply({QVariant::fromValue(QDBusVariant(props.value(name)))});
            }
            if (member == QLatin1String("Set")) {
                const QString name = message.arguments().value(1).toString();
                setProperty(path, target, name, message.arguments().value(2).value<QDBusVariant>().variant());
                return reply();
            }
        }
        if (path == adapterPath && iface == adapterIface) {
            const QString sender = message.service();
            if (!isPowered()) {
                return error(QStringLiteral("org.bluez.Error.NotReady"), QStringLiteral("Resource Not Ready"));
            }
            if (member == QLatin1String("SetDiscoveryFilter")) {
                const QVariantMap filter = qdbus_cast<QVariantMap>(message.arguments().value(0));
                const QVariant rssi = filter.value(QStringLiteral("RSSI"));
                // bluez parse_rssi(): must be int16 in [-127, 20].
                if (rssi.isValid() && (rssi.metaType() != QMetaType::fromType<short>() || rssi.toInt() < -127 || rssi.toInt() > 20)) {
                    return error(QStringLiteral("org.bluez.Error.InvalidArguments"), QStringLiteral("Invalid arguments in method call"));
                }
                m_filters[sender] = filter;
                return reply();
            }
            if (member == QLatin1String("StartDiscovery")) {
                ++m_startCount;
                if (m_clients.contains(sender)) {
                    return error(QStringLiteral("org.bluez.Error.InProgress"), QStringLiteral("Operation already in progress"));
                }
                m_clients.insert(sender);
                updateDiscovering();
                return reply();
            }
            if (member == QLatin1String("StopDiscovery")) {
                if (!m_clients.remove(sender)) {
                    return error(QStringLiteral("org.bluez.Error.Failed"), QStringLiteral("No discovery started"));
                }
                updateDiscovering();
                return reply();
            }
        }
        return false;
    }

private:
    void updateDiscovering()
    {
        const bool discovering = !m_clients.isEmpty();
        if (!discovering) {
            invalidateRssi(); // bluez: invalidate_rssi_and_tx_power()
        }
        setProperty(adapterPath, adapterIface, QStringLiteral("Discovering"), discovering);
    }

    QDBusConnection m_bus;
    QMap<QString, PropertyMap> m_objects;
    QTimer m_advertTimer;
    qint16 m_advertRssi = -60;
    int m_advertJitter = 0;
    unsigned m_advertIndex = 0;
};

class FakeScreenSaver : public QObject, protected QDBusContext
{
    Q_OBJECT
    Q_CLASSINFO("D-Bus Interface", "org.freedesktop.ScreenSaver")
public:
    bool active = false;
    bool fail = false;
    int lockCalls = 0;

    void setActive(bool a)
    {
        if (a == active) {
            return;
        }
        active = a;
        Q_EMIT ActiveChanged(a);
    }

public Q_SLOTS:
    void Lock()
    {
        ++lockCalls;
        if (fail) {
            sendErrorReply(QDBusError::AccessDenied, QStringLiteral("refusing to lock (test)"));
            return;
        }
        setActive(true);
    }
    bool GetActive()
    {
        return active;
    }

Q_SIGNALS:
    void ActiveChanged(bool active);
};

class Control : public QObject
{
    Q_OBJECT
    Q_CLASSINFO("D-Bus Interface", "org.kde.proximitylock.FakeServicesControl")
public:
    Control(FakeBluez *bluez, FakeScreenSaver *saver)
        : m_bluez(bluez)
        , m_saver(saver)
    {
    }

public Q_SLOTS:
    void Reset()
    {
        m_bluez->reset();
        m_saver->fail = false;
        m_saver->lockCalls = 0;
        m_saver->setActive(false);
    }
    /// @p jitterDb: peak-to-peak variation between packets; 0 = constant value.
    void SetAdvertising(bool on, int rssi, int jitterDb)
    {
        m_bluez->setAdvertising(on, qint16(rssi), jitterDb);
    }
    void SetPowered(bool on)
    {
        m_bluez->setPowered(on);
    }
    void RemoveDevice()
    {
        m_bluez->removeDevice();
    }
    void ReAddDevice(bool paired)
    {
        m_bluez->addDevice(paired);
    }
    void Unlock()
    {
        m_saver->setActive(false);
    }
    void SetLockFails(bool fail)
    {
        m_saver->fail = fail;
    }
    int LockCalls()
    {
        return m_saver->lockCalls;
    }
    bool Locked()
    {
        return m_saver->active;
    }
    QStringList DiscoveryClients()
    {
        return m_bluez->m_clients.values();
    }
    int StartDiscoveryCalls()
    {
        return m_bluez->m_startCount;
    }
    QVariantMap DiscoveryFilter(const QString &client)
    {
        QVariantMap result = m_bluez->m_filters.value(client);
        // Report the D-Bus type of RSSI so the test can verify it is int16.
        if (result.contains(QStringLiteral("RSSI"))) {
            result.insert(QStringLiteral("RSSI.type"), QString::fromLatin1(result.value(QStringLiteral("RSSI")).metaType().name()));
        }
        return result;
    }

private:
    FakeBluez *m_bluez;
    FakeScreenSaver *m_saver;
};

int main(int argc, char **argv)
{
    QCoreApplication app(argc, argv);
    qDBusRegisterMetaType<PropertyMap>();
    qDBusRegisterMetaType<ManagedObjects>();

    QDBusConnection system = QDBusConnection::systemBus();
    QDBusConnection session = QDBusConnection::sessionBus();
    if (!system.isConnected() || !session.isConnected()) {
        qFatal("fakeservices: buses not available");
    }
    // Refuse to impersonate real services on real buses.
    if (qEnvironmentVariableIsEmpty("PROXIMITYLOCK_PRIVATE_BUSES")) {
        qFatal("fakeservices: only runs on private test buses");
    }

    FakeBluez bluez(system);
    system.registerVirtualObject(QStringLiteral("/"), &bluez, QDBusConnection::SubPath);
    if (!system.registerService(QStringLiteral("org.bluez"))) {
        qFatal("fakeservices: cannot own org.bluez");
    }

    FakeScreenSaver saver;
    session.registerObject(QStringLiteral("/ScreenSaver"), &saver, QDBusConnection::ExportAllSlots | QDBusConnection::ExportAllSignals);
    session.registerService(QStringLiteral("org.freedesktop.ScreenSaver"));

    Control control(&bluez, &saver);
    session.registerObject(QStringLiteral("/control"), &control, QDBusConnection::ExportAllSlots);
    // Registered last: the test waits for this name as the "ready" signal.
    session.registerService(QStringLiteral("org.kde.proximitylock.FakeServices"));

    return app.exec();
}

#include "fakeservices.moc"
