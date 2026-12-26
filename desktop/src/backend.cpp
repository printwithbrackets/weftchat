#include "backend.h"

#include <QJsonDocument>
#include <QRandomGenerator>
#include <QStringList>
#include <QtEndian>

#include "voiceframe.h"

#include <sodium.h>

#include <algorithm>
#include <utility>

namespace {
constexpr int kControl = 0;
constexpr int kChat = 1;
constexpr int kPresence = 2;
constexpr int kVoice = 3;

QString randomHex(int bytes)
{
    static const char digits[] = "0123456789abcdef";
    QString out;
    out.reserve(bytes * 2);
    for (int i = 0; i < bytes; i += 4) {
        quint32 value = QRandomGenerator::system()->generate();
        for (int b = 0; b < 4 && i + b < bytes; ++b) {
            const uchar byte = uchar(value >> (b * 8));
            out.append(QLatin1Char(digits[byte >> 4]));
            out.append(QLatin1Char(digits[byte & 0xF]));
        }
    }
    return out;
}
} // namespace

Backend::Backend(QObject *parent)
    : QObject(parent)
{
    if (sodium_init() < 0)
        qFatal("libsodium initialization failed");

    connect(&m_net, &Net::connected, this, &Backend::onNetConnected);
    connect(&m_net, &Net::disconnected, this, &Backend::onNetDisconnected);
    connect(&m_net, &Net::connectFailed, this, &Backend::onNetConnectFailed);
    connect(&m_net, &Net::frameReceived, this, &Backend::onFrame);

    connect(&m_audio, &Audio::localFrame, this, &Backend::onLocalAudio);
    connect(&m_audio, &Audio::levelChanged, this, &Backend::onAudioLevel);
    connect(&m_audio, &Audio::audioError, this, &Backend::onAudioError);

    m_typingTimer.setInterval(1000);
    connect(&m_typingTimer, &QTimer::timeout, this, &Backend::tickTyping);
    m_typingTimer.start();

    m_latencyTimer.setInterval(2000);
    connect(&m_latencyTimer, &QTimer::timeout, this, &Backend::refreshLatency);
    m_latencyTimer.start();
}

Backend::~Backend()
{
    m_net.stop();
    m_audio.stop();
}

// ---------------------------------------------------------------------------
// Connection and authentication
// ---------------------------------------------------------------------------

bool Backend::connectTo(const QString &host, int port, const QString &username,
                        const QString &password, bool registerMode)
{
    const QString cleanHost = host.trimmed();
    const QString cleanUser = username.trimmed();
    if (cleanHost.isEmpty()) {
        setError(tr("Enter a server address."));
        return false;
    }
    if (port < 1 || port > 65535) {
        setError(tr("The port must be between 1 and 65535."));
        return false;
    }
    if (cleanUser.isEmpty() && !password.isEmpty()) {
        setError(tr("Enter a username."));
        return false;
    }

    m_host = cleanHost;
    m_port = port;
    m_pendingUsername = cleanUser;
    m_pendingPassword = password;
    m_pendingMode = registerMode ? "register" : "login";
    if (password.isEmpty()) {
        const QString token = m_settings.value(tokenKey(cleanHost, port, cleanUser)).toString();
        if (token.isEmpty()) {
            setError(tr("Enter a password."));
            return false;
        }
        m_pendingMode = "resume";
    }

    m_settings.setValue("last/host", cleanHost);
    m_settings.setValue("last/port", port);
    if (!cleanUser.isEmpty())
        m_settings.setValue("last/username", cleanUser);
    emit savedSessionChanged();

    clearError();
    setState("connecting");
    m_clientNonce = randomHex(32);

    QString error;
    if (!m_net.start(cleanHost, quint16(port), &error)) {
        setState("disconnected");
        setError(error);
        return false;
    }
    return true;
}

bool Backend::resumeSaved()
{
    const QString host = m_settings.value("last/host").toString();
    const int port = m_settings.value("last/port", 9100).toInt();
    const QString user = m_settings.value("last/username").toString();
    if (host.isEmpty() || user.isEmpty())
        return false;
    return connectTo(host, port, user, QString(), false);
}

void Backend::logout()
{
    m_net.stop();
    m_audio.stop();
    m_voiceChannelId = 0;
    m_voiceMembers.clear();
    m_currentChannelId = 0;
    m_currentGuildId = 0;
    m_presence.clear();
    m_typing.clear();
    m_typingText.clear();
    setState("disconnected");
    emit voiceChanged();
    emit voiceMembersChanged();
    emit presenceChanged();
    emit typingChanged();
}

void Backend::clearError()
{
    if (m_errorMessage.isEmpty())
        return;
    m_errorMessage.clear();
    emit errorMessageChanged();
}

void Backend::onNetConnected()
{
    sendHello();
}

void Backend::onNetDisconnected(int reason)
{
    m_audio.stop();
    m_voiceChannelId = 0;
    m_voiceMembers.clear();
    emit voiceChanged();
    emit voiceMembersChanged();

    if (m_state != "disconnected") {
        setState("disconnected");
        if (reason != WN_OK)
            setError(tr("Disconnected from the server: %1").arg(QString::fromUtf8(wn_error_string(wn_result_t(reason)))));
        else
            setError(tr("Disconnected from the server."));
    }
}

void Backend::onNetConnectFailed(int reason)
{
    setState("disconnected");
    setError(tr("Could not connect: %1").arg(QString::fromUtf8(wn_error_string(wn_result_t(reason)))));
}

void Backend::sendHello()
{
    QJsonObject o;
    o["t"] = "hello";
    o["v"] = 1;
    o["mode"] = m_pendingMode;
    o["client_nonce"] = m_clientNonce;

    if (m_pendingMode == "resume") {
        o["token"] = m_settings.value(tokenKey(m_host, m_port, m_pendingUsername)).toString();
    } else {
        o["username"] = m_pendingUsername;
        o["password"] = m_pendingPassword;
    }
    setState("authenticating");
    sendJson(o, kControl);
}

void Backend::handleHelloOk(const QJsonObject &o)
{
    const QJsonObject user = o.value("user").toObject();
    const QJsonObject server = o.value("server").toObject();
    const QString user_ = user.value("username").toString();
    const QString serverNonce = server.value("server_nonce").toString();
    const QString pubHex = server.value("pubkey").toString();
    const QString sigHex = server.value("signature").toString();

    // 1. Verify the signature over the transcript this client started.
    const QByteArray pub = QByteArray::fromHex(pubHex.toLatin1());
    const QByteArray sig = QByteArray::fromHex(sigHex.toLatin1());
    const QByteArray msg = QStringLiteral("weftchat-hello-v1|%1|%2|%3")
                               .arg(m_clientNonce, serverNonce, user_)
                               .toUtf8();
    if (pub.size() != crypto_sign_PUBLICKEYBYTES || sig.size() != crypto_sign_BYTES
        || crypto_sign_verify_detached(reinterpret_cast<const unsigned char *>(sig.constData()),
                                       reinterpret_cast<const unsigned char *>(msg.constData()),
                                       size_t(msg.size()),
                                       reinterpret_cast<const unsigned char *>(pub.constData())) != 0) {
        fail(tr("The server's identity signature did not verify. Refusing to continue."));
        return;
    }

    // 2. Compare against the key pinned on first use. A changed key is a hard
    //    stop: it means either a new server or an interception attempt.
    const QString pin = pinKey(m_host, m_port);
    const QString pinned = m_settings.value(pin).toString();
    if (pinned.isEmpty()) {
        m_settings.setValue(pin, pubHex);
    } else if (pinned.compare(pubHex, Qt::CaseInsensitive) != 0) {
        fail(tr("The server's key changed since you last connected. If you did not "
                "reinstall or move the server, stop: someone may be intercepting traffic."));
        return;
    }

    m_selfId = qint64(user.value("id").toVariant().toLongLong());
    m_username = user_;
    m_serverName = server.value("name").toString();
    m_fingerprint = server.value("fingerprint").toString();
    m_guilds = o.value("guilds").toArray();
    m_dmChannels = o.value("dm_channels").toArray();

    const QString token = o.value("token").toString();
    if (!token.isEmpty())
        m_settings.setValue(tokenKey(m_host, m_port, m_username), token);

    m_pendingPassword.clear();
    emit identityChanged();
    emit guildsChanged();
    emit dmChannelsChanged();
    emit savedSessionChanged();

    setState("online");
    selectFirstTextChannel();
    emit toast(tr("Connected to %1").arg(m_serverName.isEmpty() ? m_host : m_serverName));
}

void Backend::fail(const QString &message)
{
    setError(message);
    setState("disconnected");
    m_net.stop();
    m_audio.stop();
}

// ---------------------------------------------------------------------------
// Frame dispatch
// ---------------------------------------------------------------------------

void Backend::onFrame(int channel, const QByteArray &payload)
{
    if (channel == kVoice) {
        const VoiceFrame::Parsed vf = VoiceFrame::parse(payload);
        if (!vf.valid || vf.kind != VoiceFrame::KindAudio)
            return;
        m_audio.pushRemoteFrame(vf.streamId, vf.sequence, vf.payload);
        return;
    }

    QJsonParseError err;
    const QJsonDocument doc = QJsonDocument::fromJson(payload, &err);
    if (err.error != QJsonParseError::NoError || !doc.isObject())
        return;
    const QJsonObject o = doc.object();
    const QString t = o.value("t").toString();

    if (t == "hello_ok") {
        handleHelloOk(o);
        return;
    }
    if (t == "error") {
        const QString message = o.value("message").toString();
        setError(message);
        if (o.value("fatal").toBool()) {
            setState("disconnected");
            m_audio.stop();
        }
        return;
    }
    if (t == "msg") {
        addMessage(o);
        if (qint64(o.value("channel_id").toVariant().toLongLong()) == m_currentChannelId)
            emit messagesChanged();
        return;
    }
    if (t == "history") {
        const QJsonArray msgs = o.value("messages").toArray();
        for (const auto &v : msgs)
            addMessage(v.toObject());
        if (qint64(o.value("channel_id").toVariant().toLongLong()) == m_currentChannelId)
            emit messagesChanged();
        return;
    }
    if (t == "presence_snapshot") {
        m_presence.clear();
        for (const auto &v : o.value("users").toArray()) {
            const QJsonObject u = v.toObject();
            PresenceInfo p;
            p.id = qint64(u.value("id").toVariant().toLongLong());
            p.username = u.value("username").toString();
            p.status = u.value("status").toString("online");
            p.voiceChannel = qint64(u.value("voice_channel_id").toVariant().toLongLong());
            m_presence.insert(p.id, p);
        }
        refreshPresence();
        return;
    }
    if (t == "presence") {
        PresenceInfo p;
        p.id = qint64(o.value("user_id").toVariant().toLongLong());
        p.username = o.value("username").toString();
        p.status = o.value("status").toString();
        p.voiceChannel = qint64(o.value("voice_channel_id").toVariant().toLongLong());
        if (p.status == "offline")
            m_presence.remove(p.id);
        else
            m_presence.insert(p.id, p);
        refreshPresence();
        return;
    }
    if (t == "typing") {
        const qint64 cid = qint64(o.value("channel_id").toVariant().toLongLong());
        const qint64 uid = qint64(o.value("user_id").toVariant().toLongLong());
        if (uid == m_selfId)
            return;
        TypingInfo info;
        info.username = o.value("username").toString();
        info.until = QDateTime::currentMSecsSinceEpoch() + 5000;
        m_typing[cid].insert(uid, info);
        updateTypingText();
        return;
    }
    if (t == "voice_state") {
        const QJsonValue cidValue = o.value("channel_id");
        const qint64 cid = cidValue.isNull() ? 0 : qint64(cidValue.toVariant().toLongLong());
        m_voiceMembers.clear();
        bool selfPresent = false;
        for (const auto &v : o.value("members").toArray()) {
            const QJsonObject m = v.toObject();
            const qint64 uid = qint64(m.value("user_id").toVariant().toLongLong());
            if (uid == m_selfId)
                selfPresent = true;
            QVariantMap member;
            member["id"] = uid;
            member["username"] = m.value("username").toString();
            member["muted"] = m.value("muted").toBool();
            m_voiceMembers.append(member);
        }

        if (selfPresent) {
            m_voiceChannelId = cid;
            if (!m_audio.running())
                m_audio.start();
            emit voiceChanged();
            emit voiceMembersChanged();
        } else if (cid != 0 && cid == m_voiceChannelId) {
            // We were removed from the channel we thought we were in.
            m_voiceChannelId = 0;
            m_audio.stop();
            emit voiceChanged();
            emit voiceMembersChanged();
        } else if (cid == 0) {
            emit voiceMembersChanged();
        }
        // A voice_state for a different channel is someone else's business.
        return;
    }
    if (t == "dm_opened") {
        const QJsonObject ch = o.value("channel").toObject();
        const qint64 id = qint64(ch.value("id").toVariant().toLongLong());
        bool exists = false;
        for (const auto &v : std::as_const(m_dmChannels)) {
            if (qint64(v.toObject().value("id").toVariant().toLongLong()) == id) {
                exists = true;
                break;
            }
        }
        if (!exists) {
            m_dmChannels.append(ch);
            emit dmChannelsChanged();
        }
        selectChannel(id);
        return;
    }
    if (t == "guild_created") {
        const QJsonObject g = o.value("guild").toObject();
        m_guilds.append(g);
        emit guildsChanged();
        selectGuild(qint64(g.value("id").toVariant().toLongLong()));
        return;
    }
    if (t == "channel_created") {
        const qint64 gid = qint64(o.value("guild_id").toVariant().toLongLong());
        const QJsonObject ch = o.value("channel").toObject();
        for (int i = 0; i < m_guilds.size(); ++i) {
            QJsonObject g = m_guilds.at(i).toObject();
            if (qint64(g.value("id").toVariant().toLongLong()) != gid)
                continue;
            QJsonArray chans = g.value("channels").toArray();
            chans.append(ch);
            g["channels"] = chans;
            m_guilds.replace(i, g);
            break;
        }
        emit guildsChanged();
        if (gid == m_currentGuildId)
            emit channelsChanged();
        return;
    }
}

// ---------------------------------------------------------------------------
// Messages, presence and typing
// ---------------------------------------------------------------------------

void Backend::addMessage(const QJsonObject &o)
{
    const qint64 id = qint64(o.value("id").toVariant().toLongLong());
    const qint64 cid = qint64(o.value("channel_id").toVariant().toLongLong());
    if (id <= 0 || cid <= 0 || m_seen[cid].contains(id))
        return;
    m_seen[cid].insert(id);

    const QJsonObject from = o.value("from").toObject();
    Message m;
    m.id = id;
    m.channelId = cid;
    m.userId = qint64(from.value("id").toVariant().toLongLong());
    m.username = from.value("username").toString();
    m.body = o.value("body").toString();
    m.ts = qint64(o.value("ts").toVariant().toLongLong());

    QVector<Message> &vec = m_messages[cid];
    auto it = std::lower_bound(vec.begin(), vec.end(), m.id,
                               [](const Message &a, qint64 value) { return a.id < value; });
    vec.insert(it, m);
}

QVariantList Backend::messages() const
{
    QVariantList out;
    const auto it = m_messages.constFind(m_currentChannelId);
    if (it == m_messages.constEnd())
        return out;
    out.reserve(it->size());
    for (const Message &m : *it) {
        QVariantMap row;
        row["id"] = m.id;
        row["userId"] = m.userId;
        row["username"] = m.username;
        row["body"] = m.body;
        row["ts"] = m.ts;
        out.append(row);
    }
    return out;
}

void Backend::refreshMessages()
{
    emit messagesChanged();
}

void Backend::refreshPresence()
{
    emit presenceChanged();
}

QVariantList Backend::presence() const
{
    QVector<PresenceInfo> users = m_presence.values().toVector();
    std::sort(users.begin(), users.end(), [](const PresenceInfo &a, const PresenceInfo &b) {
        if (a.status != b.status)
            return a.status == "online";
        return a.username.compare(b.username, Qt::CaseInsensitive) < 0;
    });
    QVariantList out;
    for (const PresenceInfo &p : users) {
        QVariantMap row;
        row["id"] = p.id;
        row["username"] = p.username;
        row["status"] = p.status;
        row["voiceChannel"] = p.voiceChannel;
        out.append(row);
    }
    return out;
}

void Backend::notifyTyping()
{
    if (m_currentChannelId == 0)
        return;
    const qint64 now = QDateTime::currentMSecsSinceEpoch();
    if (now - m_lastTypingSent < 3000)
        return;
    m_lastTypingSent = now;
    QJsonObject o;
    o["t"] = "typing";
    o["channel_id"] = m_currentChannelId;
    sendJson(o, kPresence, false);
}

void Backend::tickTyping()
{
    const qint64 now = QDateTime::currentMSecsSinceEpoch();
    bool changed = false;
    for (auto it = m_typing.begin(); it != m_typing.end();) {
        auto &users = it.value();
        for (auto uit = users.begin(); uit != users.end();) {
            if (uit->until <= now) {
                uit = users.erase(uit);
                changed = true;
            } else {
                ++uit;
            }
        }
        if (users.isEmpty()) {
            it = m_typing.erase(it);
        } else {
            ++it;
        }
    }
    updateTypingText();
    if (changed)
        emit typingChanged();
}

void Backend::updateTypingText()
{
    QString text;
    const auto users = m_typing.value(m_currentChannelId);
    if (users.size() == 1) {
        text = tr("%1 is typing…").arg(users.begin()->username);
    } else if (users.size() == 2) {
        QStringList names;
        for (const auto &u : users)
            names.append(u.username);
        text = tr("%1 and %2 are typing…").arg(names.at(0), names.at(1));
    } else if (users.size() > 2) {
        text = tr("Several people are typing…");
    }
    if (text != m_typingText) {
        m_typingText = text;
        emit typingChanged();
    }
}

// ---------------------------------------------------------------------------
// Actions
// ---------------------------------------------------------------------------

void Backend::selectGuild(qint64 id)
{
    if (m_currentGuildId == id)
        return;
    m_currentGuildId = id;
    emit currentGuildChanged();
    emit channelsChanged();

    // If the selected channel belongs to another guild (or to DMs), move to
    // the first text channel of the new guild.
    const qint64 cidGuild = channelGuildId(m_currentChannelId);
    if (cidGuild != id)
        selectFirstTextChannel();
}

void Backend::selectChannel(qint64 id)
{
    if (id == m_currentChannelId)
        return;
    m_currentChannelId = id;
    const qint64 gid = channelGuildId(id);
    if (gid != 0 && gid != m_currentGuildId) {
        m_currentGuildId = gid;
        emit currentGuildChanged();
        emit channelsChanged();
    }
    emit currentChannelChanged();
    refreshMessages();
    updateTypingText();

    if (id != 0) {
        QJsonObject o;
        o["t"] = "history";
        o["channel_id"] = id;
        o["limit"] = 50;
        sendJson(o, kChat);
    }
}

void Backend::selectFirstTextChannel()
{
    if (m_guilds.isEmpty())
        return;
    int guildIndex = 0;
    for (int i = 0; i < m_guilds.size(); ++i) {
        if (qint64(m_guilds.at(i).toObject().value("id").toVariant().toLongLong()) == m_currentGuildId) {
            guildIndex = i;
            break;
        }
    }
    const QJsonObject guild = m_guilds.at(guildIndex).toObject();
    const qint64 gid = qint64(guild.value("id").toVariant().toLongLong());
    if (m_currentGuildId != gid) {
        m_currentGuildId = gid;
        emit currentGuildChanged();
    }
    emit channelsChanged();

    qint64 firstText = 0;
    qint64 firstAny = 0;
    for (const auto &v : guild.value("channels").toArray()) {
        const QJsonObject ch = v.toObject();
        const qint64 id = qint64(ch.value("id").toVariant().toLongLong());
        if (firstAny == 0)
            firstAny = id;
        if (ch.value("kind").toString() == "text") {
            firstText = id;
            break;
        }
    }
    selectChannel(firstText != 0 ? firstText : firstAny);
}

void Backend::sendMessage(const QString &body)
{
    const QString text = body.trimmed();
    if (text.isEmpty() || m_currentChannelId == 0)
        return;
    QJsonObject o;
    o["t"] = "send";
    o["nonce"] = randomHex(8);
    o["channel_id"] = m_currentChannelId;
    o["body"] = text;
    sendJson(o, kChat);
    m_lastTypingSent = 0;
}

void Backend::createGuild(const QString &name)
{
    if (name.trimmed().size() < 2)
        return;
    QJsonObject o;
    o["t"] = "create_guild";
    o["name"] = name.trimmed();
    sendJson(o, kControl);
}

void Backend::createChannel(const QString &name, const QString &kind)
{
    if (m_currentGuildId == 0 || name.trimmed().isEmpty())
        return;
    QJsonObject o;
    o["t"] = "create_channel";
    o["guild_id"] = m_currentGuildId;
    o["name"] = name.trimmed();
    o["kind"] = kind;
    sendJson(o, kControl);
}

void Backend::openDM(const QString &username)
{
    if (username.trimmed().isEmpty())
        return;
    QJsonObject o;
    o["t"] = "dm_open";
    o["username"] = username.trimmed();
    sendJson(o, kControl);
}

void Backend::joinVoice(qint64 channelId)
{
    if (channelId == 0 || channelId == m_voiceChannelId)
        return;
    if (m_voiceChannelId != 0)
        leaveVoice();

    QJsonObject o;
    o["t"] = "join_voice";
    o["channel_id"] = channelId;
    sendJson(o, kControl);

    m_voiceChannelId = channelId;
    emit voiceChanged();
    if (!m_audio.running())
        m_audio.start();
}

void Backend::leaveVoice()
{
    if (m_voiceChannelId == 0)
        return;
    QJsonObject o;
    o["t"] = "leave_voice";
    sendJson(o, kControl);
    m_voiceChannelId = 0;
    m_voiceMembers.clear();
    m_audio.stop();
    emit voiceChanged();
    emit voiceMembersChanged();
}

void Backend::setMuted(bool muted)
{
    if (m_muted == muted)
        return;
    m_muted = muted;
    m_audio.setMuted(muted);
    emit audioStateChanged();
}

void Backend::setDeafened(bool deafened)
{
    if (m_deafened == deafened)
        return;
    m_deafened = deafened;
    m_audio.setDeafened(deafened);
    if (deafened)
        setMuted(true);
    emit audioStateChanged();
}

void Backend::refreshLatency()
{
    const int rtt = m_net.rttMs();
    if (rtt != m_latencyMs) {
        m_latencyMs = rtt;
        emit latencyChanged();
    }
}

// ---------------------------------------------------------------------------
// Audio bridge
// ---------------------------------------------------------------------------

void Backend::onLocalAudio(const QByteArray &opus)
{
    if (m_voiceChannelId == 0 || m_selfId <= 0)
        return;
    QByteArray frame = VoiceFrame::build(VoiceFrame::KindAudio, quint32(m_selfId),
                                         m_voiceSeq++, opus);
    m_net.sendFrame(kVoice, frame, false);
}

void Backend::onAudioLevel(qreal level)
{
    if (qFuzzyCompare(level, m_selfLevel))
        return;
    m_selfLevel = level;
    emit selfLevelChanged();
}

void Backend::onAudioError(const QString &message)
{
    emit toast(message);
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

void Backend::sendJson(const QJsonObject &obj, int channel, bool reliable)
{
    const QByteArray data = QJsonDocument(obj).toJson(QJsonDocument::Compact);
    m_net.sendFrame(channel, data, reliable);
}

void Backend::setState(const QString &state)
{
    if (m_state == state)
        return;
    m_state = state;
    emit stateChanged();
}

void Backend::setError(const QString &message)
{
    m_errorMessage = message;
    emit errorMessageChanged();
}

QVariantList Backend::channels() const
{
    for (const auto &v : m_guilds) {
        const QJsonObject g = v.toObject();
        if (qint64(g.value("id").toVariant().toLongLong()) == m_currentGuildId)
            return g.value("channels").toArray().toVariantList();
    }
    return {};
}

QString Backend::currentChannelName() const
{
    const QJsonObject ch = findChannel(m_currentChannelId);
    return ch.value("name").toString();
}

QString Backend::voiceChannelName() const
{
    if (m_voiceChannelId == 0)
        return {};
    return findChannel(m_voiceChannelId).value("name").toString();
}

QJsonObject Backend::findChannel(qint64 channelId) const
{
    for (const auto &g : m_guilds) {
        for (const auto &c : g.toObject().value("channels").toArray()) {
            const QJsonObject ch = c.toObject();
            if (qint64(ch.value("id").toVariant().toLongLong()) == channelId)
                return ch;
        }
    }
    for (const auto &c : m_dmChannels) {
        const QJsonObject ch = c.toObject();
        if (qint64(ch.value("id").toVariant().toLongLong()) == channelId)
            return ch;
    }
    return {};
}

qint64 Backend::channelGuildId(qint64 channelId) const
{
    for (const auto &g : m_guilds) {
        const QJsonObject guild = g.toObject();
        for (const auto &c : guild.value("channels").toArray()) {
            if (qint64(c.toObject().value("id").toVariant().toLongLong()) == channelId)
                return qint64(guild.value("id").toVariant().toLongLong());
        }
    }
    return 0;
}

QString Backend::tokenKey(const QString &host, int port, const QString &username) const
{
    return QStringLiteral("session/%1:%2/%3/token").arg(host).arg(port).arg(username.toLower());
}

QString Backend::pinKey(const QString &host, int port) const
{
    return QStringLiteral("pin/%1:%2").arg(host).arg(port);
}

bool Backend::hasSavedSession() const
{
    const QString host = m_settings.value("last/host").toString();
    const QString user = m_settings.value("last/username").toString();
    if (host.isEmpty() || user.isEmpty())
        return false;
    const int port = m_settings.value("last/port", 9100).toInt();
    return !m_settings.value(tokenKey(host, port, user)).toString().isEmpty();
}
