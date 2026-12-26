import QtQuick
import QtQuick.Controls
import QtQuick.Controls.Material
import QtQuick.Layouts

Item {
    id: root

    property var textChannels: backend.channels.filter(function (c) { return c.kind === "text" })
    property var voiceChannels: backend.channels.filter(function (c) { return c.kind === "voice" })

    function send() {
        const text = composer.text
        if (text.trim().length === 0)
            return
        backend.sendMessage(text)
        composer.text = ""
    }

    RowLayout {
        anchors.fill: parent
        spacing: 0

        // ------------------------------------------------------------------
        // Guild rail
        // ------------------------------------------------------------------
        Rectangle {
            Layout.preferredWidth: 72
            Layout.fillHeight: true
            color: theme.backgroundAlt

            ColumnLayout {
                anchors.fill: parent
                anchors.topMargin: 12
                anchors.bottomMargin: 12
                spacing: 8

                Repeater {
                    model: backend.guilds

                    delegate: Item {
                        Layout.preferredWidth: 52
                        Layout.preferredHeight: 52
                        Layout.alignment: Qt.AlignHCenter

                        Rectangle {
                            anchors.fill: parent
                            radius: Math.min(theme.radius > 0 ? theme.radius : 26, 26)
                            color: modelData.id === backend.currentGuildId ? theme.accent : theme.surface

                            Text {
                                anchors.centerIn: parent
                                text: modelData.name.length > 0 ? modelData.name.charAt(0).toUpperCase() : "?"
                                color: modelData.id === backend.currentGuildId ? theme.background : theme.text
                                font.bold: true
                                font.pixelSize: 20
                            }

                            TapHandler { onTapped: backend.selectGuild(modelData.id) }
                        }
                    }
                }

                Rectangle {
                    Layout.preferredWidth: 40
                    Layout.preferredHeight: 40
                    Layout.alignment: Qt.AlignHCenter
                    radius: Math.min(theme.radius, 20)
                    color: theme.surface

                    Text {
                        anchors.centerIn: parent
                        text: "+"
                        color: theme.textMuted
                        font.pixelSize: 22
                    }

                    TapHandler { onTapped: guildDialog.open() }
                }

                Item { Layout.fillHeight: true }
            }
        }

        // ------------------------------------------------------------------
        // Channels
        // ------------------------------------------------------------------
        Rectangle {
            Layout.preferredWidth: 248
            Layout.fillHeight: true
            color: theme.backgroundAlt

            ColumnLayout {
                anchors.fill: parent
                spacing: 0

                Item {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 56

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 16
                        anchors.rightMargin: 12
                        spacing: 8

                        Text {
                            Layout.fillWidth: true
                            text: backend.serverName.length > 0 ? backend.serverName : backend.username
                            color: theme.text
                            font.bold: true
                            font.pixelSize: 16
                            elide: Text.ElideRight
                        }

                        Text {
                            text: "＋"
                            color: theme.textMuted
                            font.pixelSize: 18
                            TapHandler { onTapped: channelDialog.open() }
                        }
                    }

                    Rectangle {
                        anchors.bottom: parent.bottom
                        width: parent.width
                        height: 1
                        color: theme.background
                    }
                }

                Flickable {
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    contentHeight: channelColumn.implicitHeight
                    clip: true
                    boundsBehavior: Flickable.StopAtBounds

                    Column {
                        id: channelColumn
                        width: parent.width
                        topPadding: 4
                        spacing: 1

                        Text {
                            text: qsTr("TEXT CHANNELS")
                            leftPadding: 18
                            topPadding: 12
                            bottomPadding: 4
                            color: theme.textMuted
                            font.pixelSize: 11
                            font.bold: true
                        }

                        Repeater {
                            model: root.textChannels
                            delegate: ChannelRow {
                                width: channelColumn.width
                                channel: modelData
                                selected: modelData.id === backend.currentChannelId
                            }
                        }

                        Text {
                            text: qsTr("VOICE CHANNELS")
                            leftPadding: 18
                            topPadding: 14
                            bottomPadding: 4
                            color: theme.textMuted
                            font.pixelSize: 11
                            font.bold: true
                        }

                        Repeater {
                            model: root.voiceChannels
                            delegate: ChannelRow {
                                width: channelColumn.width
                                channel: modelData
                                inVoice: backend.voiceChannelId === modelData.id
                            }
                        }

                        Text {
                            visible: backend.dmChannels.length > 0
                            text: qsTr("DIRECT MESSAGES")
                            leftPadding: 18
                            topPadding: 14
                            bottomPadding: 4
                            color: theme.textMuted
                            font.pixelSize: 11
                            font.bold: true
                        }

                        Repeater {
                            model: backend.dmChannels
                            delegate: ChannelRow {
                                width: channelColumn.width
                                channel: modelData
                                selected: modelData.id === backend.currentChannelId
                            }
                        }

                        Item { width: 1; height: 8 }
                    }
                }

                VoicePanel { Layout.fillWidth: true }

                Rectangle {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 58
                    color: theme.backgroundAlt

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 12
                        anchors.rightMargin: 10
                        spacing: 8

                        Avatar {
                            name: backend.username
                            size: 30
                        }

                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 0

                            Text {
                                Layout.fillWidth: true
                                text: backend.username
                                color: theme.text
                                font.pixelSize: 13
                                font.bold: true
                                elide: Text.ElideRight
                            }

                            Text {
                                text: backend.latencyMs > 0 ? qsTr("%1 ms").arg(backend.latencyMs) : qsTr("connected")
                                color: theme.textMuted
                                font.pixelSize: 11
                            }
                        }

                        Text {
                            text: qsTr("Sign out")
                            color: theme.textMuted
                            font.pixelSize: 12
                            TapHandler { onTapped: backend.logout() }
                        }
                    }
                }
            }
        }

        // ------------------------------------------------------------------
        // Messages
        // ------------------------------------------------------------------
        Rectangle {
            Layout.fillWidth: true
            Layout.fillHeight: true
            color: theme.background

            ColumnLayout {
                anchors.fill: parent
                spacing: 0

                Item {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 56

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 20
                        anchors.rightMargin: 20
                        spacing: 8

                        Text {
                            text: backend.currentChannelId === 0
                                  ? ""
                                  : backend.currentChannelName.length > 0
                                    ? (root.voiceChannels.some(function (c) { return c.id === backend.currentChannelId }) ? "🔊" : "#")
                                    : "#"
                            color: theme.textMuted
                            font.pixelSize: 20
                        }

                        Text {
                            text: backend.currentChannelName
                            color: theme.text
                            font.bold: true
                            font.pixelSize: 16
                        }

                        Item { Layout.fillWidth: true }

                        Text {
                            text: backend.latencyMs > 0 ? qsTr("%1 ms").arg(backend.latencyMs) : ""
                            color: theme.textMuted
                            font.pixelSize: 12
                        }
                    }

                    Rectangle {
                        anchors.bottom: parent.bottom
                        width: parent.width
                        height: 1
                        color: theme.surface
                    }
                }

                Item {
                    Layout.fillWidth: true
                    Layout.fillHeight: true

                    ListView {
                        id: messageList
                        anchors.fill: parent
                        clip: true
                        model: backend.messages
                        delegate: MessageRow {}

                        ScrollBar.vertical: ScrollBar {}

                        onCountChanged: Qt.callLater(function () { messageList.positionViewAtEnd() })
                    }

                    Text {
                        anchors.centerIn: parent
                        visible: backend.messages.length === 0 && backend.currentChannelId !== 0
                        text: qsTr("No messages yet. Say hello.")
                        color: theme.textMuted
                        font.pixelSize: 14
                    }
                }

                Text {
                    Layout.fillWidth: true
                    Layout.leftMargin: 20
                    Layout.preferredHeight: 22
                    text: backend.typingText
                    color: theme.textMuted
                    font.pixelSize: 12
                    font.italic: true
                    elide: Text.ElideRight
                }

                Rectangle {
                    Layout.fillWidth: true
                    Layout.preferredHeight: composerBox.implicitHeight + 20
                    color: theme.background

                    Rectangle {
                        id: composerBox
                        anchors.left: parent.left
                        anchors.right: parent.right
                        anchors.top: parent.top
                        anchors.leftMargin: 18
                        anchors.rightMargin: 18
                        anchors.topMargin: 4
                        implicitHeight: composer.implicitHeight + 16
                        radius: Math.min(theme.radius, 10)
                        color: theme.backgroundAlt
                        border.width: 1
                        border.color: composer.activeFocus ? theme.accent : theme.surface

                        TextArea {
                            id: composer
                            anchors.fill: parent
                            anchors.margins: 8
                            placeholderText: qsTr("Message #%1").arg(backend.currentChannelName)
                            color: theme.text
                            placeholderTextColor: theme.textMuted
                            wrapMode: TextArea.Wrap
                            selectByMouse: true
                            background: null

                            onTextChanged: {
                                if (text.length > 0)
                                    backend.notifyTyping()
                            }

                            Keys.onPressed: function (event) {
                                if ((event.key === Qt.Key_Return || event.key === Qt.Key_Enter)
                                        && !(event.modifiers & Qt.ShiftModifier)) {
                                    root.send()
                                    event.accepted = true
                                }
                            }
                        }
                    }
                }
            }
        }

        // ------------------------------------------------------------------
        // Members
        // ------------------------------------------------------------------
        Rectangle {
            Layout.preferredWidth: 224
            Layout.fillHeight: true
            color: theme.backgroundAlt
            visible: root.width > 980

            ColumnLayout {
                anchors.fill: parent
                spacing: 0

                Text {
                    Layout.fillWidth: true
                    Layout.leftMargin: 16
                    Layout.topMargin: 18
                    Layout.bottomMargin: 8
                    text: qsTr("ONLINE — %1").arg(backend.presence.length)
                    color: theme.textMuted
                    font.pixelSize: 11
                    font.bold: true
                }

                ListView {
                    Layout.fillWidth: true
                    Layout.fillHeight: true
                    clip: true
                    model: backend.presence

                    delegate: Item {
                        width: ListView.view ? ListView.view.width : 0
                        height: 34

                        RowLayout {
                            anchors.fill: parent
                            anchors.leftMargin: 14
                            anchors.rightMargin: 12
                            spacing: 8

                            Rectangle {
                                width: 8
                                height: 8
                                radius: 4
                                color: modelData.status === "online" ? theme.success : theme.textMuted
                            }

                            Text {
                                Layout.fillWidth: true
                                text: modelData.username
                                color: modelData.id === backend.selfId ? theme.text : theme.textMuted
                                font.pixelSize: 13
                                elide: Text.ElideRight
                            }

                            Text {
                                visible: modelData.voiceChannel > 0
                                text: "🔊"
                                font.pixelSize: 11
                            }
                        }

                        TapHandler {
                            onTapped: {
                                if (modelData.id !== backend.selfId)
                                    backend.openDM(modelData.username)
                            }
                        }
                    }
                }
            }
        }
    }

    // ----------------------------------------------------------------------
    // Dialogs
    // ----------------------------------------------------------------------
    Dialog {
        id: guildDialog
        parent: Overlay.overlay
        anchors.centerIn: parent
        modal: true
        width: 360
        title: qsTr("Create a server")
        standardButtons: Dialog.Ok | Dialog.Cancel

        onAccepted: {
            backend.createGuild(guildName.text)
            guildName.text = ""
        }

        TextField {
            id: guildName
            width: parent ? parent.width : 320
            placeholderText: qsTr("Server name")
        }
    }

    Dialog {
        id: channelDialog
        parent: Overlay.overlay
        anchors.centerIn: parent
        modal: true
        width: 360
        title: qsTr("Create a channel")
        standardButtons: Dialog.Ok | Dialog.Cancel

        onAccepted: {
            backend.createChannel(channelName.text, channelKind.currentIndex === 0 ? "text" : "voice")
            channelName.text = ""
        }

        ColumnLayout {
            width: parent ? parent.width : 320
            spacing: 10

            TextField {
                id: channelName
                Layout.fillWidth: true
                placeholderText: qsTr("Channel name")
            }

            ComboBox {
                id: channelKind
                Layout.fillWidth: true
                model: [qsTr("Text channel"), qsTr("Voice channel")]
            }
        }
    }

    Connections {
        target: backend
        function onCurrentChannelChanged() {
            Qt.callLater(function () { messageList.positionViewAtEnd() })
        }
    }
}
