import QtQuick
import QtQuick.Layouts

// One row in the channel sidebar. Text channels select; voice channels join.
Item {
    id: root
    property var channel
    property bool selected: false
    property bool inVoice: false

    height: 34

    Rectangle {
        anchors.fill: parent
        anchors.leftMargin: 8
        anchors.rightMargin: 8
        radius: Math.min(theme.radius, 6)
        color: hover.hovered || root.selected ? theme.surface : "transparent"

        RowLayout {
            anchors.fill: parent
            anchors.leftMargin: 10
            anchors.rightMargin: 8
            spacing: 8

            Text {
                text: root.channel.kind === "voice" ? "🔊"
                      : root.channel.kind === "dm" ? "@"
                      : "#"
                color: root.selected ? theme.text : theme.textMuted
                font.pixelSize: 14
            }

            Text {
                Layout.fillWidth: true
                text: root.channel.name
                color: root.selected ? theme.text : theme.textMuted
                font.pixelSize: 14
                elide: Text.ElideRight
            }

            Rectangle {
                visible: root.inVoice
                width: 6
                height: 6
                radius: 3
                color: theme.success
            }
        }

        HoverHandler { id: hover }
        TapHandler {
            onTapped: root.channel.kind === "voice"
                      ? backend.joinVoice(root.channel.id)
                      : backend.selectChannel(root.channel.id)
        }
    }
}
