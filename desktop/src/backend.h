#ifndef BACKEND_H
#define BACKEND_H

#include <QDateTime>
#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QObject>
#include <QSet>
#include <QSettings>
#include <QStringList>
#include <QTimer>
#include <QVariantList>
#include <QVector>

#include "audio.h"
#include "net.h"

// Backend is the whole client state machine: connection, authentication,
// guilds/channels, message history, presence, typing and voice. QML reads
// plain properties and calls Q_INVOKABLE actions; no protocol knowledge
// leaks into the UI.
class Backend : public QObject {
    Q_OBJECT

    Q_PROPERTY(QString state READ state NOTIFY stateChanged)
    Q_PROPERTY(QString serverName READ serverName NOTIFY identityChanged)
    Q_PROPERTY(QString fingerprint READ fingerprint NOTIFY identityChanged)
    Q_PROPERTY(QString username READ username NOTIFY identityChanged)
    Q_PROPERTY(qint64 selfId READ selfId NOTIFY identityChanged)
    Q_PROPERTY(QVariantList guilds READ guilds NOTIFY guildsChanged)
    Q_PROPERTY(QVariantList dmChannels READ dmChannels NOTIFY dmChannelsChanged)
    Q_PROPERTY(QVariantList channels READ channels NOTIFY channelsChanged)
    Q_PROPERTY(qint64 currentGuildId READ currentGuildId NOTIFY currentGuildChanged)
    Q_PROPERTY(qint64 currentChannelId READ currentChannelId NOTIFY currentChannelChanged)
    Q_PROPERTY(QString currentChannelName READ currentChannelName NOTIFY currentChannelChanged)
    Q_PROPERTY(QVariantList messages READ messages NOTIFY messagesChanged)
    Q_PROPERTY(QVariantList presence READ presence NOTIFY presenceChanged)
    Q_PROPERTY(qint64 voiceChannelId READ voiceChannelId NOTIFY voiceChanged)
    Q_PROPERTY(QString voiceChannelName READ voiceChannelName NOTIFY voiceChanged)
    Q_PROPERTY(QVariantList voiceMembers READ voiceMembers NOTIFY voiceMembersChanged)
    Q_PROPERTY(bool muted READ muted NOTIFY audioStateChanged)
    Q_PROPERTY(bool deafened READ deafened NOTIFY audioStateChanged)
    Q_PROPERTY(qreal selfLevel READ selfLevel NOTIFY selfLevelChanged)
    Q_PROPERTY(QString typingText READ typingText NOTIFY typingChanged)
    Q_PROPERTY(QString errorMessage READ errorMessage NOTIFY errorMessageChanged)
    Q_PROPERTY(QString lastHost READ lastHost NOTIFY savedSessionChanged)
    Q_PROPERTY(int lastPort READ lastPort NOTIFY savedSessionChanged)
    Q_PROPERTY(QString savedUsername READ savedUsername NOTIFY savedSessionChanged)
    Q_PROPERTY(bool hasSavedSession READ hasSavedSession NOTIFY savedSessionChanged)
    Q_PROPERTY(int latencyMs READ latencyMs NOTIFY latencyChanged)

public:
    explicit Backend(QObject *parent = nullptr);
    ~Backend() override;

    QString state() const { return m_state; }
    QString serverName() const { return m_serverName; }
    QString fingerprint() const { return m_fingerprint; }
    QString username() const { return m_username; }
    qint64 selfId() const { return m_selfId; }
    QVariantList guilds() const { return m_guilds.toVariantList(); }
    QVariantList dmChannels() const { return m_dmChannels.toVariantList(); }
    QVariantList channels() const;
    qint64 currentGuildId() const { return m_currentGuildId; }
    qint64 currentChannelId() const { return m_currentChannelId; }
    QString currentChannelName() const;
    QVariantList messages() const;
    QVariantList presence() const;
    qint64 voiceChannelId() const { return m_voiceChannelId; }
    QString voiceChannelName() const;
    QVariantList voiceMembers() const { return m_voiceMembers; }
    bool muted() const { return m_muted; }
    bool deafened() const { return m_deafened; }
    qreal selfLevel() const { return m_selfLevel; }
    QString typingText() const { return m_typingText; }
    QString errorMessage() const { return m_errorMessage; }
    QString lastHost() const { return m_settings.value("last/host").toString(); }
    int lastPort() const { return m_settings.value("last/port", 9100).toInt(); }
    QString savedUsername() const { return m_settings.value("last/username").toString(); }
    bool hasSavedSession() const;
    int latencyMs() const { return m_latencyMs; }

    Q_INVOKABLE bool connectTo(const QString &host, int port, const QString &username,
                               const QString &password, bool registerMode);
    Q_INVOKABLE bool resumeSaved();
    Q_INVOKABLE void logout();
    Q_INVOKABLE void clearError();

    Q_INVOKABLE void selectGuild(qint64 id);
    Q_INVOKABLE void selectChannel(qint64 id);
    Q_INVOKABLE void sendMessage(const QString &body);
    Q_INVOKABLE void notifyTyping();
    Q_INVOKABLE void createGuild(const QString &name);
    Q_INVOKABLE void createChannel(const QString &name, const QString &kind);
    Q_INVOKABLE void openDM(const QString &username);
    Q_INVOKABLE void joinVoice(qint64 channelId);
    Q_INVOKABLE void leaveVoice();
    Q_INVOKABLE void setMuted(bool muted);
    Q_INVOKABLE void setDeafened(bool deafened);
    Q_INVOKABLE void refreshLatency();

signals:
    void stateChanged();
    void identityChanged();
    void guildsChanged();
    void dmChannelsChanged();
    void channelsChanged();
    void currentGuildChanged();
    void currentChannelChanged();
    void messagesChanged();
    void presenceChanged();
    void voiceChanged();
    void voiceMembersChanged();
    void audioStateChanged();
    void selfLevelChanged();
    void typingChanged();
    void errorMessageChanged();
    void savedSessionChanged();
    void latencyChanged();
    void toast(QString message);

private:
    struct Message {
        qint64 id = 0;
        qint64 channelId = 0;
        qint64 userId = 0;
        QString username;
        QString body;
        qint64 ts = 0;
    };
    struct PresenceInfo {
        qint64 id = 0;
        QString username;
        QString status;
        qint64 voiceChannel = 0;
    };
    struct TypingInfo {
        QString username;
        qint64 until = 0;
    };

    void onNetConnected();
    void onNetDisconnected(int reason);
    void onNetConnectFailed(int reason);
    void onFrame(int channel, const QByteArray &payload);
    void onLocalAudio(const QByteArray &opus);
    void onAudioLevel(qreal level);
    void onAudioError(const QString &message);
    void tickTyping();

    void sendJson(const QJsonObject &obj, int channel = 0, bool reliable = true);
    void sendHello();
    void handleHelloOk(const QJsonObject &o);
    void fail(const QString &message);
    void setState(const QString &state);
    void setError(const QString &message);

    void addMessage(const QJsonObject &o);
    void refreshMessages();
    void refreshPresence();
    void updateTypingText();
    void selectFirstTextChannel();

    qint64 channelGuildId(qint64 channelId) const;
    QJsonObject findChannel(qint64 channelId) const;
    QString tokenKey(const QString &host, int port, const QString &username) const;
    QString pinKey(const QString &host, int port) const;

    Net m_net;
    Audio m_audio;
    QSettings m_settings;

    QString m_state = "disconnected";
    QString m_serverName;
    QString m_fingerprint;
    QString m_username;
    qint64 m_selfId = 0;
    QJsonArray m_guilds;
    QJsonArray m_dmChannels;
    qint64 m_currentGuildId = 0;
    qint64 m_currentChannelId = 0;
    QHash<qint64, QVector<Message>> m_messages;
    QHash<qint64, QSet<qint64>> m_seen;
    QHash<qint64, PresenceInfo> m_presence;
    QHash<qint64, QHash<qint64, TypingInfo>> m_typing;
    QVariantList m_voiceMembers;
    qint64 m_voiceChannelId = 0;
    bool m_muted = false;
    bool m_deafened = false;
    qreal m_selfLevel = 0;
    QString m_typingText;
    QString m_errorMessage;
    int m_latencyMs = 0;

    QString m_host;
    int m_port = 0;
    QString m_pendingUsername;
    QString m_pendingPassword;
    QString m_pendingMode;
    QString m_clientNonce;
    quint32 m_voiceSeq = 0;
    qint64 m_lastTypingSent = 0;
    QTimer m_typingTimer;
    QTimer m_latencyTimer;
};

#endif
