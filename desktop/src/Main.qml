import QtQuick
import QtQuick.Controls
import QtQuick.Controls.Material

ApplicationWindow {
    id: window

    width: 1200
    height: 780
    minimumWidth: 900
    minimumHeight: 560
    visible: true
    title: "weftchat"
    color: theme.background

    Material.theme: Material.Dark
    Material.accent: theme.accent
    Material.background: theme.background
    Material.foreground: theme.text
    Material.roundedScale: theme.radius

    property bool shortcutsOpen: false

    Loader {
        anchors.fill: parent
        sourceComponent: backend.state === "online" ? chatComponent : loginComponent
    }

    Component {
        id: chatComponent
        Chat {}
    }

    Component {
        id: loginComponent
        Login {}
    }

    ShortcutsOverlay {
        open: window.shortcutsOpen
        onClosed: window.shortcutsOpen = false
    }

    // Toast for errors and connection notices.
    Rectangle {
        id: toast

        property string message: ""

        anchors.horizontalCenter: parent.horizontalCenter
        anchors.bottom: parent.bottom
        anchors.bottomMargin: 24
        width: Math.min(window.width - 64, toastText.implicitWidth + 40)
        height: 42
        radius: Math.min(theme.radius, 8)
        color: theme.surface
        border.width: 1
        border.color: theme.backgroundAlt
        opacity: 0
        visible: opacity > 0
        z: 10

        function show(text) {
            if (text.length === 0)
                return
            toast.message = text
            toast.opacity = 1
            toastTimer.restart()
        }

        Text {
            id: toastText
            anchors.centerIn: parent
            width: Math.min(window.width - 104, implicitWidth)
            text: toast.message
            color: theme.text
            font.pixelSize: 13
            elide: Text.ElideRight
        }

        Behavior on opacity { NumberAnimation { duration: 160 } }

        Timer {
            id: toastTimer
            interval: 3500
            onTriggered: toast.opacity = 0
        }
    }

    Shortcut {
        sequence: "Ctrl+Q"
        context: Qt.ApplicationShortcut
        onActivated: Qt.quit()
    }

    Shortcut {
        sequence: "?"
        context: Qt.ApplicationShortcut
        enabled: !window.shortcutsOpen
                 && !(window.activeFocusItem && window.activeFocusItem.text !== undefined)
        onActivated: window.shortcutsOpen = true
    }

    Shortcut {
        sequences: [StandardKey.Cancel]
        context: Qt.ApplicationShortcut
        enabled: window.shortcutsOpen
        onActivated: window.shortcutsOpen = false
    }

    Connections {
        target: backend
        function onToast(message) { toast.show(message) }
        function onErrorMessageChanged() { toast.show(backend.errorMessage) }
    }
}
