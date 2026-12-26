#ifndef NET_H
#define NET_H

#include <QByteArray>
#include <QObject>
#include <QString>

#include <atomic>
#include <mutex>
#include <thread>

#include "weft_net.h"

// Net wraps one weft-net client endpoint. A dedicated thread owns the poll
// loop; Qt signals carry frames and lifecycle events back to the GUI thread.
//
// weft-net's contract says no wn_* call may begin once wn_endpoint_destroy has
// started (a blocked poller is the one exception). stop() therefore joins the
// poll thread before destroying the endpoint, and every send takes the same
// mutex.
class Net : public QObject {
    Q_OBJECT

public:
    explicit Net(QObject *parent = nullptr);
    ~Net() override;

    bool start(const QString &host, quint16 port, QString *error);
    void stop();
    void sendFrame(int channel, const QByteArray &payload, bool reliable);
    bool isConnected() const { return m_connected.load(); }
    int rttMs() const;

signals:
    void connected();
    void disconnected(int reason);
    void connectFailed(int reason);
    void frameReceived(int channel, QByteArray payload);

private:
    void run();

    wn_endpoint_t *m_ep = nullptr;
    wn_peer_id_t m_peer = 0;
    std::thread m_thread;
    std::atomic_bool m_running{false};
    std::atomic_bool m_connected{false};
    mutable std::mutex m_mutex;
};

#endif
