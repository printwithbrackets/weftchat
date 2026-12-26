#include <QGuiApplication>
#include <QQmlApplicationEngine>
#include <QQmlContext>
#include <QQuickStyle>
#include <QQuickWindow>
#include <QTimer>

#include "backend.h"
#include "theme.h"

int main(int argc, char *argv[])
{
    QGuiApplication app(argc, argv);
    app.setApplicationName("weftchat");
    app.setApplicationDisplayName("weftchat");
    app.setOrganizationName("weftchat");
    app.setDesktopFileName("weftchat");

    QQuickStyle::setStyle("Material");

    Theme theme;
    Backend backend;

    QQmlApplicationEngine engine;
    engine.rootContext()->setContextProperty("theme", &theme);
    engine.rootContext()->setContextProperty("backend", &backend);

    QObject::connect(&engine, &QQmlApplicationEngine::objectCreationFailed, &app,
                     [] { QCoreApplication::exit(1); }, Qt::QueuedConnection);

    engine.load(QUrl(QStringLiteral("qrc:/Main.qml")));

    // Headless options, used by bin/screenshot, the test harness, and agents
    // that need to drive the app without touching the desktop.
    const QStringList args = app.arguments();
    auto valueOf = [&args](const QString &name) {
        const int i = args.indexOf(name);
        return i >= 0 ? args.value(i + 1) : QString();
    };

    const QString host = valueOf(QStringLiteral("--host"));
    const QString user = valueOf(QStringLiteral("--user"));
    const QString password = valueOf(QStringLiteral("--password"));
    const int port = valueOf(QStringLiteral("--port")).toInt();
    const bool autoLogin = !host.isEmpty() && !user.isEmpty() && !password.isEmpty();
    const bool autoRegister = args.contains(QStringLiteral("--register"));

    if (autoLogin) {
        QTimer::singleShot(100, &app, [&backend, host, user, password, port, autoRegister] {
            backend.connectTo(host, port > 0 ? port : 9100, user, password, autoRegister);
        });
    }

    const int shotIndex = args.indexOf(QStringLiteral("--screenshot"));
    if (shotIndex >= 0) {
        const QString path = args.value(shotIndex + 1);
        QTimer::singleShot(autoLogin ? 3500 : 1200, &app, [&app, &engine, path] {
            if (auto *window = qobject_cast<QQuickWindow *>(engine.rootObjects().value(0))) {
                if (!window->grabWindow().save(path))
                    qWarning("could not save screenshot to %s", qPrintable(path));
            }
            app.quit();
        });
    }

    return app.exec();
}
