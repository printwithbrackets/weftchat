#ifndef THEME_H
#define THEME_H

#include <QColor>
#include <QFileSystemWatcher>
#include <QObject>
#include <QTimer>

// Theme follows Omarchy's current theme live: colors come from
// ~/.local/state/omarchy/current/theme/colors.toml and the corner radius from
// Hyprland's decoration:rounding. A theme switch replaces files and symlinks,
// so the watcher re-arms itself after every change.
class Theme : public QObject {
    Q_OBJECT
    Q_PROPERTY(QColor background READ background NOTIFY changed)
    Q_PROPERTY(QColor backgroundAlt READ backgroundAlt NOTIFY changed)
    Q_PROPERTY(QColor surface READ surface NOTIFY changed)
    Q_PROPERTY(QColor text READ text NOTIFY changed)
    Q_PROPERTY(QColor textMuted READ textMuted NOTIFY changed)
    Q_PROPERTY(QColor accent READ accent NOTIFY changed)
    Q_PROPERTY(QColor danger READ danger NOTIFY changed)
    Q_PROPERTY(QColor success READ success NOTIFY changed)
    Q_PROPERTY(int radius READ radius NOTIFY changed)

public:
    explicit Theme(QObject *parent = nullptr);

    QColor background() const { return m_background; }
    QColor backgroundAlt() const { return m_backgroundAlt; }
    QColor surface() const { return m_surface; }
    QColor text() const { return m_text; }
    QColor textMuted() const { return m_textMuted; }
    QColor accent() const { return m_accent; }
    QColor danger() const { return m_danger; }
    QColor success() const { return m_success; }
    int radius() const { return m_radius; }

signals:
    void changed();

private:
    void reload();
    void armWatcher();

    QFileSystemWatcher m_watcher;
    QTimer m_debounce;
    QColor m_background;
    QColor m_backgroundAlt;
    QColor m_surface;
    QColor m_text;
    QColor m_textMuted;
    QColor m_accent;
    QColor m_danger;
    QColor m_success;
    int m_radius = 0;
};

#endif
