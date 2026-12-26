import QtQuick

// A small round avatar with an initial. The hue is derived from the name so
// the same person keeps the same colour across sessions and clients.
Item {
    id: root
    property string name: ""
    property int size: 38

    width: size
    height: size

    function colorFor(value) {
        let h = 0;
        for (let i = 0; i < value.length; ++i)
            h = (h * 31 + value.charCodeAt(i)) % 360;
        return Qt.hsla(h / 360, 0.48, 0.62, 1);
    }

    Rectangle {
        anchors.fill: parent
        radius: width / 2
        color: root.colorFor(root.name)

        Text {
            anchors.centerIn: parent
            text: root.name.length > 0 ? root.name.charAt(0).toUpperCase() : "?"
            color: theme.background
            font.bold: true
            font.pixelSize: Math.max(12, Math.round(root.size * 0.42))
        }
    }
}
