#include <QtTest>

#include "voiceframe.h"

// The voice header is the one piece of the wire format the client builds by
// hand, and a mismatch here is silent: audio just never plays. These tests
// pin the byte layout down.
class VoiceFrameTest : public QObject {
    Q_OBJECT

private slots:
    void headerLayoutIsStable()
    {
        const QByteArray frame =
            VoiceFrame::build(VoiceFrame::KindAudio, 0x01020304, 0x05060708, QByteArray("\x7f\x80"));

        QCOMPARE(frame.size(), 12);
        QCOMPARE(quint8(frame[0]), quint8(1)); // version
        QCOMPARE(quint8(frame[1]), quint8(0)); // audio
        QCOMPARE(quint8(frame[2]), quint8(0x01));
        QCOMPARE(quint8(frame[3]), quint8(0x02));
        QCOMPARE(quint8(frame[4]), quint8(0x03));
        QCOMPARE(quint8(frame[5]), quint8(0x04));
        QCOMPARE(quint8(frame[6]), quint8(0x05));
        QCOMPARE(quint8(frame[7]), quint8(0x06));
        QCOMPARE(quint8(frame[8]), quint8(0x07));
        QCOMPARE(quint8(frame[9]), quint8(0x08));
        QCOMPARE(frame.mid(10), QByteArray("\x7f\x80"));
    }

    void roundTrip()
    {
        const QByteArray opus("\x01\x02\x03opus");
        const QByteArray frame = VoiceFrame::build(VoiceFrame::KindAudio, 42, 7, opus);
        const VoiceFrame::Parsed parsed = VoiceFrame::parse(frame);

        QVERIFY(parsed.valid);
        QCOMPARE(parsed.kind, quint8(VoiceFrame::KindAudio));
        QCOMPARE(parsed.streamId, quint32(42));
        QCOMPARE(parsed.sequence, quint32(7));
        QCOMPARE(parsed.payload, opus);
    }

    void rejectsShortFrame()
    {
        QVERIFY(!VoiceFrame::parse(QByteArray(9, '\0')).valid);
        QVERIFY(!VoiceFrame::parse(QByteArray()).valid);
    }

    void rejectsUnknownVersion()
    {
        QByteArray frame = VoiceFrame::build(VoiceFrame::KindAudio, 1, 1, "x");
        frame[0] = char(2);
        QVERIFY(!VoiceFrame::parse(frame).valid);
    }

    void emptyPayloadIsLegal()
    {
        const VoiceFrame::Parsed parsed =
            VoiceFrame::parse(VoiceFrame::build(VoiceFrame::KindAudio, 1, 2, QByteArray()));
        QVERIFY(parsed.valid);
        QVERIFY(parsed.payload.isEmpty());
    }
};

QTEST_MAIN(VoiceFrameTest)
#include "voiceframe_tests.moc"
