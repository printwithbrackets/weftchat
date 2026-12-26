#include "net.h"

#include <QMetaObject>

Net::Net(QObject *parent)
    : QObject(parent)
{
}

Net::~Net()
{
    stop();
}

bool Net::start(const QString &host, quint16 port, QString *error)
{
    stop();

    wn_config_t cfg;
    wn_config_default(&cfg);
    cfg.channel_count = 4;

    wn_endpoint_t *ep = nullptr;
    wn_result_t r = wn_client_create(&cfg, &ep);
    if (r != WN_OK) {
        if (error)
            *error = QString::fromUtf8(wn_error_string(r));
        return false;
    }

    wn_address_t addr{};
    const QByteArray h = host.toUtf8();
    if (h.size() >= int(sizeof(addr.host))) {
        wn_endpoint_destroy(ep);
        if (error)
            *error = tr("Server address is too long.");
        return false;
    }
    memcpy(addr.host, h.constData(), size_t(h.size()));
    addr.port = port;

    wn_peer_id_t peer = 0;
    r = wn_connect(ep, &addr, &peer);
    if (r != WN_OK) {
        wn_endpoint_destroy(ep);
        if (error)
            *error = QString::fromUtf8(wn_error_string(r));
        return false;
    }

    {
        std::lock_guard<std::mutex> lock(m_mutex);
        m_ep = ep;
        m_peer = peer;
    }
    m_running.store(true);
    m_connected.store(false);
    m_thread = std::thread(&Net::run, this);
    return true;
}

void Net::stop()
{
    m_running.store(false);
    if (m_thread.joinable())
        m_thread.join();

    std::lock_guard<std::mutex> lock(m_mutex);
    if (m_ep) {
        wn_endpoint_destroy(m_ep);
        m_ep = nullptr;
        m_peer = 0;
    }
    m_connected.store(false);
}

void Net::sendFrame(int channel, const QByteArray &payload, bool reliable)
{
    std::lock_guard<std::mutex> lock(m_mutex);
    if (!m_ep || m_peer == WN_INVALID_PEER)
        return;
    wn_send(m_ep, m_peer, uint8_t(channel),
            reliable ? WN_RELIABLE_ORDERED : WN_UNRELIABLE,
            reinterpret_cast<const uint8_t *>(payload.constData()), size_t(payload.size()));
}

int Net::rttMs() const
{
    std::lock_guard<std::mutex> lock(m_mutex);
    if (!m_ep || m_peer == WN_INVALID_PEER)
        return 0;
    return int(wn_peer_rtt_ms(m_ep, m_peer));
}

void Net::run()
{
    while (m_running.load()) {
        wn_event_t ev{};
        if (!wn_poll_event(m_ep, &ev, 100))
            continue;

        switch (ev.event_type) {
        case WN_EVENT_CONNECTED:
            m_connected.store(true);
            emit connected();
            break;
        case WN_EVENT_CONNECT_FAILED:
            m_connected.store(false);
            emit connectFailed(int(ev.disconnect_reason));
            break;
        case WN_EVENT_DISCONNECTED:
            m_connected.store(false);
            emit disconnected(int(ev.disconnect_reason));
            m_running.store(false);
            break;
        case WN_EVENT_DATA: {
            QByteArray payload(reinterpret_cast<const char *>(ev.data), int(ev.data_len));
            emit frameReceived(int(ev.channel), payload);
            break;
        }
        default:
            break;
        }
    }
}
