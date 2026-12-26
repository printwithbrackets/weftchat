#ifndef AUDIO_H
#define AUDIO_H

#include <QByteArray>
#include <QHash>
#include <QList>
#include <QObject>
#include <QTimer>

class QAudioSource;
class QAudioSink;
class QIODevice;
struct OpusEncoder;
struct OpusDecoder;

// Audio owns the voice path: 48 kHz mono Opus, 20 ms frames, one encoder for
// the local microphone and one decoder per remote stream. A 20 ms timer mixes
// every decoded stream into a single output device.
class Audio : public QObject {
    Q_OBJECT

public:
    explicit Audio(QObject *parent = nullptr);
    ~Audio() override;

    bool start();
    void stop();
    bool running() const { return m_running; }

    void setMuted(bool muted) { m_muted = muted; }
    void setDeafened(bool deafened);
    void pushRemoteFrame(quint32 streamId, quint32 seq, const QByteArray &opus);

signals:
    void localFrame(QByteArray opus);
    void levelChanged(qreal level);
    void audioError(QString message);

private:
    struct Stream {
        OpusDecoder *decoder = nullptr;
        QList<QByteArray> frames;
        qint64 lastMs = 0;
    };

    void onCaptureReady();
    void mixTick();
    void dropStream(quint32 id);

    OpusEncoder *m_encoder = nullptr;
    QAudioSource *m_source = nullptr;
    QIODevice *m_input = nullptr;
    QAudioSink *m_sink = nullptr;
    QIODevice *m_output = nullptr;
    QByteArray m_accum;
    QHash<quint32, Stream *> m_streams;
    QTimer m_timer;
    bool m_running = false;
    bool m_muted = false;
    bool m_deafened = false;
};

#endif
