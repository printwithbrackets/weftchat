import QtQuick
import QtQuick.Controls
import QtQuick.Controls.Material
import QtQuick.Layouts

// The voice dock: shown only while connected to a voice channel. It lists who
// else is in the channel and exposes mute, deafen and leave.
Rectangle {
    id: root
    visible: backend.voiceChannelId !== 0
    implicitHeight: visible ? content.implicitHeight + 24 : 0
    color: theme.surface

    ColumnLayout {
        id: content
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        anchors.margins: 12
        spacing: 8

        RowLayout {
            Layout.fillWidth: true

            Rectangle {
                width: 8
                height: 8
                radius: 4
                color: theme.success
            }

            ColumnLayout {
                Layout.fillWidth: true
                spacing: 0
                Text {
                    text: qsTr("Voice connected")
                    color: theme.success
                    font.pixelSize: 12
                    font.bold: true
                }
                Text {
                    Layout.fillWidth: true
                    text: backend.voiceChannelName
                    color: theme.text
                    font.pixelSize: 14
                    elide: Text.ElideRight
                }
            }
        }

        // Self level: a thin bar that moves while the microphone is open.
        Rectangle {
            Layout.fillWidth: true
            height: 3
            radius: 2
            color: theme.backgroundAlt

            Rectangle {
                height: parent.height
                radius: parent.radius
                width: parent.width * Math.min(1, backend.selfLevel)
                color: backend.muted ? theme.textMuted : theme.accent
                Behavior on width { NumberAnimation { duration: 80 } }
            }
        }

        Repeater {
            model: backend.voiceMembers

            RowLayout {
                Layout.fillWidth: true
                spacing: 8

                Rectangle {
                    width: 6
                    height: 6
                    radius: 3
                    color: theme.success
                }
                Text {
                    Layout.fillWidth: true
                    text: modelData.username
                    color: theme.text
                    font.pixelSize: 13
                    elide: Text.ElideRight
                }
                Text {
                    visible: modelData.muted
                    text: qsTr("muted")
                    color: theme.textMuted
                    font.pixelSize: 11
                }
            }
        }

        RowLayout {
            Layout.fillWidth: true
            spacing: 6

            Button {
                Layout.fillWidth: true
                flat: true
                text: backend.muted ? qsTr("Unmute") : qsTr("Mute")
                onClicked: backend.setMuted(!backend.muted)
            }
            Button {
                Layout.fillWidth: true
                flat: true
                text: backend.deafened ? qsTr("Undeafen") : qsTr("Deafen")
                onClicked: backend.setDeafened(!backend.deafened)
            }
            Button {
                Layout.fillWidth: true
                flat: true
                text: qsTr("Leave")
                onClicked: backend.leaveVoice()
            }
        }
    }
}
