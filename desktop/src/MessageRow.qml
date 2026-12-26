import QtQuick
import QtQuick.Layouts

// A single chat message. Bodies are rendered as plain text, never rich text,
// so a message can't inject markup into another user's client.
Item {
    id: root
    required property var modelData

    width: ListView.view ? ListView.view.width : parent.width
    height: layout.implicitHeight + 12

    RowLayout {
        id: layout
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        anchors.leftMargin: 18
        anchors.rightMargin: 18
        anchors.topMargin: 6
        spacing: 12

        Avatar {
            name: root.modelData.username
            size: 38
            Layout.alignment: Qt.AlignTop
        }

        ColumnLayout {
            Layout.fillWidth: true
            spacing: 2

            RowLayout {
                spacing: 8
                Text {
                    text: root.modelData.username
                    color: theme.accent
                    font.bold: true
                    font.pixelSize: 14
                }
                Text {
                    text: Qt.formatDateTime(new Date(root.modelData.ts), "HH:mm")
                    color: theme.textMuted
                    font.pixelSize: 12
                }
            }

            Text {
                Layout.fillWidth: true
                text: root.modelData.body
                color: theme.text
                font.pixelSize: 14
                wrapMode: Text.Wrap
                textFormat: Text.PlainText
            }
        }
    }
}
