#include "audio.h"

#include <QAudioFormat>
#include <QAudioSink>
#include <QAudioSource>
#include <QDateTime>
#include <QList>
#include <QMediaDevices>
#include <QtEndian>

#include <opus/opus.h>

#include <cmath>
#include <utility>

namespace {
constexpr int kSampleRate = 48000;
constexpr int kFrameSamples = 960;                 // 20 ms
constexpr int kFrameBytes = kFrameSamples * 2;     // int16 mono
constexpr int kMaxOpus = 400;                      // matches the protocol cap
} // namespace

Audio::Audio(QObject *parent)
    : QObject(parent)
{
    m_timer.setInterval(20);
    m_timer.setTimerType(Qt::PreciseTimer);
    connect(&m_timer, &QTimer::timeout, this, &Audio::mixTick);
}

Audio::~Audio()
{
    stop();
}

bool Audio::start()
{
    if (m_running)
        return true;

    int err = 0;
    m_encoder = opus_encoder_create(kSampleRate, 1, OPUS_APPLICATION_VOIP, &err);
    if (!m_encoder || err != OPUS_OK) {
        emit audioError(tr("Could not create the Opus encoder (error %1).").arg(err));
        return false;
    }
    opus_encoder_ctl(m_encoder, OPUS_SET_BITRATE(32000));
    opus_encoder_ctl(m_encoder, OPUS_SET_INBAND_FEC(1));
    opus_encoder_ctl(m_encoder, OPUS_SET_PACKET_LOSS_PERC(10));
    opus_encoder_ctl(m_encoder, OPUS_SET_COMPLEXITY(5));
    opus_encoder_ctl(m_encoder, OPUS_SET_SIGNAL(OPUS_SIGNAL_VOICE));

    QAudioFormat format;
    format.setSampleRate(kSampleRate);
    format.setChannelCount(1);
    format.setSampleFormat(QAudioFormat::Int16);

    const QAudioDevice inputDevice = QMediaDevices::defaultAudioInput();
    if (!inputDevice.isNull()) {
        m_source = new QAudioSource(inputDevice, format, this);
        m_source->setBufferSize(kFrameBytes * 4);
        m_input = m_source->start();
        if (m_input) {
            connect(m_input, &QIODevice::readyRead, this, &Audio::onCaptureReady);
        } else {
            emit audioError(tr("Could not open the microphone: %1").arg(m_source->error()));
            delete m_source;
            m_source = nullptr;
        }
    } else {
        emit audioError(tr("No microphone was found; you can still listen."));
    }

    const QAudioDevice outputDevice = QMediaDevices::defaultAudioOutput();
    if (!outputDevice.isNull()) {
        m_sink = new QAudioSink(outputDevice, format, this);
        m_sink->setBufferSize(kFrameBytes * 6);
        m_output = m_sink->start();
        if (!m_output) {
            emit audioError(tr("Could not open the speaker: %1").arg(m_sink->error()));
            delete m_sink;
            m_sink = nullptr;
        }
    } else {
        emit audioError(tr("No speaker was found."));
    }

    m_running = true;
    m_timer.start();
    return true;
}

void Audio::stop()
{
    m_timer.stop();
    m_running = false;

    if (m_input) {
        disconnect(m_input, &QIODevice::readyRead, this, &Audio::onCaptureReady);
        m_input = nullptr;
    }
    if (m_source) {
        m_source->stop();
        delete m_source;
        m_source = nullptr;
    }
    if (m_output) {
        m_output = nullptr;
    }
    if (m_sink) {
        m_sink->stop();
        delete m_sink;
        m_sink = nullptr;
    }
    for (auto it = m_streams.begin(); it != m_streams.end(); ++it) {
        if (it.value()->decoder)
            opus_decoder_destroy(it.value()->decoder);
        delete it.value();
    }
    m_streams.clear();
    m_accum.clear();

    if (m_encoder) {
        opus_encoder_destroy(m_encoder);
        m_encoder = nullptr;
    }
}

void Audio::setDeafened(bool deafened)
{
    m_deafened = deafened;
    if (deafened) {
        for (auto it = m_streams.begin(); it != m_streams.end(); ++it)
            it.value()->frames.clear();
    }
}

void Audio::onCaptureReady()
{
    if (!m_input)
        return;
    const QByteArray chunk = m_input->readAll();
    if (m_muted) {
        // Keep the device drained, but send nothing.
        m_accum.clear();
        return;
    }
    m_accum.append(chunk);

    while (m_accum.size() >= kFrameBytes) {
        const QByteArray frame = m_accum.left(kFrameBytes);
        m_accum.remove(0, kFrameBytes);

        const auto *samples = reinterpret_cast<const opus_int16 *>(frame.constData());
        unsigned char out[kMaxOpus];
        const int n = opus_encode(m_encoder, samples, kFrameSamples, out, kMaxOpus);
        if (n > 0) {
            // Report an RMS level so the UI can show a speaking indicator.
            double sum = 0;
            for (int i = 0; i < kFrameSamples; ++i)
                sum += double(samples[i]) * double(samples[i]);
            const double rms = std::sqrt(sum / kFrameSamples) / 32768.0;
            emit levelChanged(qreal(qMin(1.0, rms * 4.0)));
            emit localFrame(QByteArray(reinterpret_cast<const char *>(out), n));
        }
    }
}

void Audio::pushRemoteFrame(quint32 streamId, quint32, const QByteArray &opus)
{
    if (!m_running || m_deafened)
        return;

    Stream *stream = m_streams.value(streamId, nullptr);
    if (!stream) {
        int err = 0;
        OpusDecoder *decoder = opus_decoder_create(kSampleRate, 1, &err);
        if (!decoder || err != OPUS_OK) {
            if (decoder)
                opus_decoder_destroy(decoder);
            return;
        }
        stream = new Stream;
        stream->decoder = decoder;
        m_streams.insert(streamId, stream);
    }

    opus_int16 pcm[kFrameSamples];
    const int n = opus_decode(stream->decoder,
                              reinterpret_cast<const unsigned char *>(opus.constData()),
                              opus.size(), pcm, kFrameSamples, 0);
    if (n <= 0)
        return;

    stream->frames.append(QByteArray(reinterpret_cast<const char *>(pcm), n * 2));
    stream->lastMs = QDateTime::currentMSecsSinceEpoch();
    // A deep buffer adds latency; keep at most six frames (120 ms).
    while (stream->frames.size() > 6)
        stream->frames.removeFirst();
}

void Audio::mixTick()
{
    if (!m_running || !m_output || !m_sink)
        return;

    const qint64 now = QDateTime::currentMSecsSinceEpoch();
    for (auto it = m_streams.begin(); it != m_streams.end();) {
        if (now - it.value()->lastMs > 5000) {
            const quint32 id = it.key();
            ++it;
            dropStream(id);
        } else {
            ++it;
        }
    }

    QVector<int> mix(kFrameSamples, 0);
    int active = 0;
    if (!m_deafened) {
        for (Stream *stream : std::as_const(m_streams)) {
            if (stream->frames.isEmpty())
                continue;
            const QByteArray frame = stream->frames.takeFirst();
            const int count = qMin(frame.size() / 2, kFrameSamples);
            const auto *samples = reinterpret_cast<const qint16 *>(frame.constData());
            for (int i = 0; i < count; ++i)
                mix[i] += samples[i];
            ++active;
        }
    }

    // Keep the output device fed even in silence so the first remote frame
    // is not delayed by a device restart.
    if (m_sink->bytesFree() < kFrameBytes)
        return;

    QByteArray out(kFrameBytes, Qt::Uninitialized);
    auto *dst = reinterpret_cast<qint16 *>(out.data());
    for (int i = 0; i < kFrameSamples; ++i)
        dst[i] = qint16(qBound(-32768, mix[i], 32767));
    m_output->write(out);

    if (active == 0)
        emit levelChanged(0.0);
}

void Audio::dropStream(quint32 id)
{
    Stream *stream = m_streams.take(id);
    if (!stream)
        return;
    if (stream->decoder)
        opus_decoder_destroy(stream->decoder);
    delete stream;
}
