import QtQuick
import QtQuick.Controls
import QtQuick.Controls.Material
import QtQuick.Layouts

Item {
    id: root

    function submit(registerMode) {
        backend.connectTo(hostField.text, parseInt(portField.text), userField.text,
                          passField.text, registerMode)
    }

    Rectangle {
        anchors.fill: parent
        color: theme.background
    }

    // A soft accent glow behind the card, so the login screen still feels
    // like part of the desktop rather than a blank form.
    Rectangle {
        anchors.centerIn: parent
        width: 560
        height: 560
        radius: width / 2
        color: theme.accent
        opacity: 0.05
    }

    ColumnLayout {
        anchors.centerIn: parent
        width: Math.min(420, root.width - 48)
        spacing: 14

        RowLayout {
            spacing: 10
            Rectangle {
                width: 14
                height: 14
                radius: 7
                color: theme.accent
            }
            Text {
                text: "weftchat"
                color: theme.text
                font.pixelSize: 38
                font.bold: true
            }
        }

        Text {
            Layout.fillWidth: true
            text: qsTr("Encrypted text and voice over weft-net.")
            color: theme.textMuted
            font.pixelSize: 14
            wrapMode: Text.Wrap
        }

        Rectangle {
            Layout.fillWidth: true
            implicitHeight: form.implicitHeight + 40
            color: theme.surface
            radius: Math.min(theme.radius, 12)
            border.width: 1
            border.color: theme.backgroundAlt

            ColumnLayout {
                id: form
                anchors.fill: parent
                anchors.margins: 20
                spacing: 10

                RowLayout {
                    spacing: 8

                    TextField {
                        id: hostField
                        Layout.fillWidth: true
                        placeholderText: qsTr("Server address")
                        text: backend.lastHost.length > 0 ? backend.lastHost : "127.0.0.1"
                        selectByMouse: true
                    }

                    TextField {
                        id: portField
                        Layout.preferredWidth: 92
                        placeholderText: qsTr("Port")
                        text: backend.lastPort
                        validator: IntValidator { bottom: 1; top: 65535 }
                        selectByMouse: true
                    }
                }

                TextField {
                    id: userField
                    Layout.fillWidth: true
                    placeholderText: qsTr("Username")
                    text: backend.savedUsername
                    selectByMouse: true
                }

                TextField {
                    id: passField
                    Layout.fillWidth: true
                    placeholderText: qsTr("Password (8+ characters)")
                    echoMode: TextInput.Password
                    selectByMouse: true
                    onAccepted: root.submit(false)
                }

                Text {
                    Layout.fillWidth: true
                    visible: backend.errorMessage.length > 0
                    text: backend.errorMessage
                    color: theme.danger
                    font.pixelSize: 13
                    wrapMode: Text.Wrap
                }

                RowLayout {
                    spacing: 8

                    Button {
                        id: signInButton
                        Layout.fillWidth: true
                        text: qsTr("Sign in")
                        enabled: backend.state === "disconnected"
                        onClicked: root.submit(false)

                        background: Rectangle {
                            radius: Math.min(theme.radius, 8)
                            color: !signInButton.enabled ? theme.backgroundAlt
                                   : signInButton.down ? Qt.darker(theme.accent, 1.2)
                                   : theme.accent
                        }

                        contentItem: Text {
                            text: signInButton.text
                            color: signInButton.enabled ? theme.background : theme.textMuted
                            font.bold: true
                            font.pixelSize: 14
                            horizontalAlignment: Text.AlignHCenter
                            verticalAlignment: Text.AlignVCenter
                        }
                    }

                    Button {
                        id: registerButton
                        Layout.fillWidth: true
                        text: qsTr("Create account")
                        enabled: backend.state === "disconnected"
                        onClicked: root.submit(true)

                        background: Rectangle {
                            radius: Math.min(theme.radius, 8)
                            color: registerButton.down ? theme.backgroundAlt : "transparent"
                            border.width: 1
                            border.color: theme.backgroundAlt
                        }

                        contentItem: Text {
                            text: registerButton.text
                            color: theme.text
                            font.pixelSize: 14
                            horizontalAlignment: Text.AlignHCenter
                            verticalAlignment: Text.AlignVCenter
                        }
                    }
                }

                Button {
                    Layout.fillWidth: true
                    visible: backend.hasSavedSession
                    flat: true
                    text: qsTr("Continue as %1").arg(backend.savedUsername)
                    onClicked: backend.resumeSaved()
                }
            }
        }

        RowLayout {
            Layout.fillWidth: true
            spacing: 8

            BusyIndicator {
                running: backend.state === "connecting" || backend.state === "authenticating"
                visible: running
                implicitWidth: 22
                implicitHeight: 22
            }

            Text {
                Layout.fillWidth: true
                text: backend.state === "connecting"
                      ? qsTr("Connecting…")
                      : backend.state === "authenticating"
                        ? qsTr("Verifying the server and signing in…")
                        : qsTr("The server's key is pinned on first connect. Compare its fingerprint out of band.")
                color: theme.textMuted
                font.pixelSize: 12
                wrapMode: Text.Wrap
            }
        }
    }
}
