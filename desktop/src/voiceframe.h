#ifndef VOICEFRAME_H
#define VOICEFRAME_H

#include <QByteArray>
#include <QtEndian>

// The voice channel carries raw Opus packets behind a ten-byte header:
//
//   [1 version][1 kind][u32 stream id BE][u32 sequence BE][opus...]
//
// Version 1 is the only one defined; kind 0 is audio and 1 is a keepalive.
// Keeping the format in one header means the client and its tests cannot
// drift apart, and the server's C++-free implementation in hub.go mirrors it.

namespace VoiceFrame {

constexpr int HeaderSize = 10;
constexpr quint8 Version = 1;
constexpr quint8 KindAudio = 0;
constexpr quint8 KindKeepalive = 1;

struct Parsed {
    bool valid = false;
    quint8 version = 0;
    quint8 kind = 0;
    quint32 streamId = 0;
    quint32 sequence = 0;
    QByteArray payload;
};

inline QByteArray build(quint8 kind, quint32 streamId, quint32 sequence,
                        const QByteArray &payload)
{
    QByteArray frame(HeaderSize, '\0');
    frame[0] = char(Version);
    frame[1] = char(kind);
    qToBigEndian<quint32>(streamId, frame.data() + 2);
    qToBigEndian<quint32>(sequence, frame.data() + 6);
    frame.append(payload);
    return frame;
}

inline Parsed parse(const QByteArray &frame)
{
    Parsed out;
    if (frame.size() < HeaderSize)
        return out;
    out.version = quint8(frame[0]);
    out.kind = quint8(frame[1]);
    out.streamId = qFromBigEndian<quint32>(frame.constData() + 2);
    out.sequence = qFromBigEndian<quint32>(frame.constData() + 6);
    out.payload = frame.mid(HeaderSize);
    out.valid = out.version == Version;
    return out;
}

} // namespace VoiceFrame

#endif // VOICEFRAME_H
