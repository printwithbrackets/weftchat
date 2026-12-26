#include "theme.h"

#include <QDir>
#include <QFile>
#include <QJsonDocument>
#include <QJsonObject>
#include <QProcess>
#include <QStandardPaths>
#include <QTextStream>

namespace {

QString themeDir()
{
    const QString state = QStandardPaths::writableLocation(QStandardPaths::GenericStateLocation);
    // GenericStateLocation is ~/.local/state; Omarchy lives under it.
    const QString path = state + "/omarchy/current/theme";
    if (QDir(path).exists())
        return path;
    // Fall back to the hard-coded location so the app still themes when
    // XDG_STATE_HOME is unusual.
    const QString home = QDir::homePath() + "/.local/state/omarchy/current/theme";
    return QDir(home).exists() ? home : QString();
}

QColor blend(const QColor &a, const QColor &b, qreal t)
{
    return QColor::fromRgbF(
        a.redF() * (1 - t) + b.redF() * t,
        a.greenF() * (1 - t) + b.greenF() * t,
        a.blueF() * (1 - t) + b.blueF() * t);
}

int queryRadius()
{
    QProcess p;
    p.start("hyprctl", {"getoption", "decoration:rounding", "-j"});
    if (!p.waitForFinished(400))
        return 0;
    const auto doc = QJsonDocument::fromJson(p.readAllStandardOutput());
    return doc.object().value("int").toInt(0);
}

} // namespace

Theme::Theme(QObject *parent)
    : QObject(parent)
{
    m_background = QColor("#101019");
    m_backgroundAlt = QColor("#161622");
    m_surface = QColor("#1e1e2e");
    m_text = QColor("#cdd6f4");
    m_textMuted = QColor("#6c7086");
    m_accent = QColor("#89b4fa");
    m_danger = QColor("#f38ba8");
    m_success = QColor("#a6e3a1");

    m_debounce.setSingleShot(true);
    m_debounce.setInterval(120);
    connect(&m_debounce, &QTimer::timeout, this, [this] {
        reload();
        armWatcher();
    });
    connect(&m_watcher, &QFileSystemWatcher::fileChanged, this, [this] { m_debounce.start(); });
    connect(&m_watcher, &QFileSystemWatcher::directoryChanged, this, [this] { m_debounce.start(); });

    reload();
    armWatcher();
}

void Theme::armWatcher()
{
    // Re-arm from scratch: Omarchy switches themes by replacing the symlink,
    // which drops watches on the old inodes.
    if (!m_watcher.files().isEmpty())
        m_watcher.removePaths(m_watcher.files());
    if (!m_watcher.directories().isEmpty())
        m_watcher.removePaths(m_watcher.directories());

    const QString dir = themeDir();
    if (dir.isEmpty())
        return;
    m_watcher.addPath(dir);
    const QString colors = dir + "/colors.toml";
    if (QFile::exists(colors))
        m_watcher.addPath(colors);
}

void Theme::reload()
{
    const QString dir = themeDir();
    if (dir.isEmpty())
        return;

    QFile f(dir + "/colors.toml");
    if (!f.open(QIODevice::ReadOnly | QIODevice::Text))
        return;

    QHash<QString, QString> values;
    QTextStream in(&f);
    while (!in.atEnd()) {
        const QString line = in.readLine().trimmed();
        if (line.isEmpty() || line.startsWith('#'))
            continue;
        const int eq = line.indexOf('=');
        if (eq < 0)
            continue;
        const QString key = line.left(eq).trimmed();
        QString value = line.mid(eq + 1).trimmed();
        if (value.size() >= 2 && value.startsWith('"') && value.endsWith('"'))
            value = value.mid(1, value.size() - 2);
        values.insert(key, value);
    }

    auto color = [&](const QString &key, const QColor &fallback) {
        const QString v = values.value(key);
        return QColor(v).isValid() ? QColor(v) : fallback;
    };

    const QColor bg = color("background", m_background);
    const QColor fg = color("foreground", m_text);
    const QColor darkBg = color("darker_background", bg.darker(115));
    const QColor lightBg = color("lighter_background", blend(bg, fg, 0.08));

    m_background = bg;
    m_backgroundAlt = darkBg;
    m_surface = lightBg;
    m_text = fg;
    m_textMuted = color("dark_foreground", blend(fg, bg, 0.55));
    m_accent = color("accent", m_accent);
    m_danger = color("red", m_danger);
    m_success = color("green", m_success);
    m_radius = queryRadius();

    emit changed();
}
