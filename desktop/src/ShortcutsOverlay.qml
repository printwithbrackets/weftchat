import QtQuick
import QtQuick.Controls
import QtQuick.Controls.Material
import QtQuick.Layouts

// Keyboard-first help, the Omarchy way: `?` opens it, Esc closes it.
Rectangle {
    id: root
    property bool open: false
    signal closed()

    anchors.fill: parent
    visible: open
    color: Qt.rgba(0, 0, 0, 0.55)

    TapHandler {
        onTapped: root.closed()
    }

    Rectangle {
        anchors.centerIn: parent
        width: Math.min(460, root.width - 48)
        implicitHeight: keys.implicitHeight + 48
        color: theme.backgroundAlt
        radius: Math.min(theme.radius, 12)
        border.width: 1
        border.color: theme.surface

        TapHandler {} // swallow taps on the card

        ColumnLayout {
            id: keys
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 24
            spacing: 10

            Text {
                text: qsTr("Keyboard shortcuts")
                color: theme.text
                font.pixelSize: 18
                font.bold: true
            }

            Repeater {
                model: [
                    [qsTr("Enter"), qsTr("Send the message")],
                    [qsTr("Shift + Enter"), qsTr("New line")],
                    [qsTr("?"), qsTr("Show this help")],
                    [qsTr("Esc"), qsTr("Close this help")],
                    [qsTr("Ctrl + Q"), qsTr("Quit weftchat")]
                ]

                RowLayout {
                    Layout.fillWidth: true
                    spacing: 16

                    Text {
                        Layout.preferredWidth: 130
                        text: modelData[0]
                        color: theme.accent
                        font.family: "monospace"
                        font.pixelSize: 13
                    }
                    Text {
                        Layout.fillWidth: true
                        text: modelData[1]
                        color: theme.textMuted
                        font.pixelSize: 13
                        wrapMode: Text.Wrap
                    }
                }
            }
        }
    }
}
