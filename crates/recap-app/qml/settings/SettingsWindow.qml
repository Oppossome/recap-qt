import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Templates as T
import QtQuick.Dialogs
import QtMultimedia
import Recap

// 07 · Settings: one window (Windows.openSettings focuses it). Every change is written at
// once through AppSettings, which validates it; there is no Save button.
ApplicationWindow {
    id: win

    readonly property Item page: page
    // Lower-case search text; rows read it (SettingsRow.query).
    readonly property string query: searchField.text.trim().toLowerCase()
    // Every setting, keyed like settings.toml.
    readonly property var v: JSON.parse(AppSettings.values)
    // Settings the system configuration fixes (managed.toml): their rows are locked.
    readonly property var managedKeys: AppSettings.managed === "" ? [] : JSON.parse(AppSettings.managed)
    // Whether `key` (a setting or a group like `quick_access.gif`) is fixed, wholly or in part.
    function isManaged(key) {
        return managedKeys.some(m => m === key || m.startsWith(key + ".") || key.startsWith(m + "."))
    }
    property string current: "general"
    // The keys the desktop bound (GlobalShortcuts portal), or null when Recap binds its own.
    readonly property var systemKeys: AppSettings.systemShortcuts === "" ? null : JSON.parse(AppSettings.systemShortcuts)
    // Shortcuts another app holds (X11 key grabs): Recap could not bind them.
    readonly property var takenKeys: JSON.parse(AppSettings.shortcutsTaken)
    // Sections with no row matching the search (dimmed in the list).
    property var emptySections: []
    function sectionShown(id, shown) {
        const rest = emptySections.filter(x => x !== id)
        emptySections = shown ? rest : rest.concat([id])
    }

    width: 980
    height: 760
    minimumWidth: 760
    minimumHeight: 520
    visible: true
    title: "Recap Settings"
    color: Theme.bg
    font.family: Theme.sans
    font.pixelSize: Theme.fontSize

    Component.onCompleted: {
        Windows.settingsOpened()
        page.forceActiveFocus()
        const warning = Daemon.takeStartupWarning()
        if (warning !== "") toast.say(warning, "warn", "info")
    }
    onClosing: {
        Windows.settingsClosed()
        Qt.callLater(win.destroy)
    }

    // ----- values --------------------------------------------------------------------------

    function set(path, value) {
        const error = AppSettings.set(path, JSON.stringify(value))
        if (error !== "") toast.say(error, "warn", "error")
        return error
    }

    // Changes from anywhere (here, the Capture menu…) flash "Saved".
    Connections {
        target: AppSettings
        function onValuesChanged() {
            saved.flash = true
            savedTimer.restart()
        }
    }
    Timer { id: savedTimer; interval: 1400; onTriggered: saved.flash = false }

    // ----- sections ------------------------------------------------------------------------

    function sectionItem(id) {
        for (const s of sections.children)
            if (s.sectionId === id) return s
        return null
    }

    // Deep link (`recap settings recording`, the gear in the Editor…).
    // A deep-linked section stays at the top while the layout settles (fonts, the window
    // being resized by the compositor), until the user scrolls.
    property string pinned: ""

    function openAt(id) {
        pinned = id
        if (id !== "") Qt.callLater(() => scrollTo(id, false))
        win.raise()
        win.requestActivate()
    }

    function search(text) {
        searchField.text = text
    }

    function scrollTo(id, animate) {
        const s = sectionItem(id)
        if (!s || !s.visible) return
        const y = Math.max(0, Math.min(s.y + inner.y - 20, flick.contentHeight - flick.height))
        if (animate) {
            scrollAnim.to = y
            scrollAnim.restart()
        } else {
            flick.contentY = y
        }
        current = id
    }

    // The section in view is highlighted while scrolling.
    function spy() {
        if (scrollAnim.running) return
        let cur = ""
        const top = flick.contentY + 40
        for (const s of sections.children) {
            if (!s.visible || s.sectionId === undefined) continue
            if (cur === "") cur = s.sectionId
            if (s.y + inner.y <= top) cur = s.sectionId
        }
        if (flick.contentHeight > flick.height + 4 && flick.contentY + flick.height >= flick.contentHeight - 4) {
            for (let i = sections.children.length - 1; i >= 0; i--)
                if (sections.children[i].visible) { cur = sections.children[i].sectionId; break }
        }
        if (cur !== "") current = cur
    }

    function resetSection(sec) {
        AppSettings.resetSection(sec.sectionId)
        toast.say(sec.title + " reset to defaults", "restart", "ok")
    }

    readonly property var nav: [
        { id: "general", title: "General", icon: "gear", tint: "#a99dff", bg: Qt.rgba(124 / 255, 108 / 255, 1, 0.18) },
        { id: "shortcuts", title: "Shortcuts", icon: "keyboard", tint: "#a99dff", bg: Qt.rgba(124 / 255, 108 / 255, 1, 0.18) },
        { id: "capture", title: "Capture", icon: "screenshot", tint: "#a99dff", bg: Qt.rgba(124 / 255, 108 / 255, 1, 0.18) },
        { id: "annotation", title: "Annotation", icon: "pen", tint: "#ff8592", bg: Qt.rgba(1, 77 / 255, 94 / 255, 0.14) },
        { id: "recording", title: "Recording", icon: "video", tint: "#ff7a87", bg: Qt.rgba(1, 77 / 255, 94 / 255, 0.16) },
        { id: "quick-access", title: "Quick access", icon: "copy", tint: "#3ddc97", bg: Qt.rgba(61 / 255, 220 / 255, 151 / 255, 0.14) },
        { id: "files", title: "Files", icon: "folder", tint: "#ffc65c", bg: Qt.rgba(1, 176 / 255, 46 / 255, 0.16) },
        { id: "text-colour", title: "Text & colour", icon: "ocr", tint: "#6cc4ff", bg: Qt.rgba(63 / 255, 167 / 255, 1, 0.16) },
        { id: "history", title: "History", icon: "clock", tint: "#3ddc97", bg: Qt.rgba(61 / 255, 220 / 255, 151 / 255, 0.14) },
        { id: "about", title: "About", icon: "info", tint: "#959cab", bg: Qt.rgba(1, 1, 1, 0.07) }
    ]
    function navOf(id) { return nav.find(n => n.id === id) }

    // ----- lists the controls need ---------------------------------------------------------

    // What each setting may be (`settings::choices`), keyed by dotted path.
    readonly property var choices: JSON.parse(AppSettings.choices)
    readonly property var swatchColours: choices.palette
    readonly property var languages: JSON.parse(AppSettings.languages())
    function languageName(code) {
        const l = languages.find(x => x[0] === code)
        return l ? l[1] : code
    }
    MediaDevices { id: devices }
    // What the recorder targets (PipeWire node names, WASAPI endpoint ids: ASCII bytes) with
    // their descriptions. Through an Array: apply() with a typed array reads NULs in QML.
    readonly property var microphones: {
        const list = [{ v: null, l: "System default" }]
        for (const d of devices.audioInputs) {
            const id = String.fromCharCode.apply(null, Array.from(new Uint8Array(d.id)))
            list.push({ v: id, l: d.description })
        }
        const cur = v.recording.microphone_device
        if (cur && !list.some(o => o.v === cur)) list.push({ v: cur, l: cur + " (not connected)" })
        return list
    }

    FolderDialog {
        id: folderDialog
        property string key
        title: "Choose a folder"
        onAccepted: win.set(key, AppSettings.contractPath(selectedFolder.toString()))
    }
    function chooseFolder(key, path) {
        folderDialog.key = key
        folderDialog.currentFolder = AppSettings.fileUrl(path)
        folderDialog.open()
    }

    // ----- layout --------------------------------------------------------------------------

    Item {
        id: page
        anchors.fill: parent
        focus: true

        Keys.onPressed: (e) => {
            const ctrl = e.modifiers & Qt.ControlModifier
            if (ctrl && e.key === Qt.Key_F) { searchField.forceActiveFocus(); searchField.selectAll() }
            else if (ctrl && e.key === Qt.Key_W) win.close()
            // Ctrl+, in Settings itself does nothing.
            else if (ctrl && e.key === Qt.Key_Comma) {}
            else return
            e.accepted = true
        }

        // Top bar: brand, save status, search.
        Rectangle {
            id: topbar
            width: parent.width
            height: 52
            z: 3
            color: Theme.panelSolid
            Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Theme.line }

            Row {
                anchors.left: parent.left
                anchors.leftMargin: 14
                anchors.verticalCenter: parent.verticalCenter
                spacing: 10
                Logo { anchors.verticalCenter: parent.verticalCenter }
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    text: "Recap <font color='" + Theme.muted + "'>Settings</font>"
                    textFormat: Text.RichText
                    color: Theme.text
                    font.pixelSize: 14
                    font.weight: Font.Bold
                }
                Item { width: 8; height: 1 }
                Row {
                    id: saved
                    property bool flash: false
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: 6
                    readonly property color tone: flash ? Theme.green : Theme.dim
                    Icon { name: "check"; size: 14; color: saved.tone; anchors.verticalCenter: parent.verticalCenter }
                    Text {
                        text: saved.flash ? "Saved" : "Changes save automatically"
                        color: saved.tone
                        font.pixelSize: Theme.fontSmall
                        anchors.verticalCenter: parent.verticalCenter
                        Behavior on color { ColorAnimation { duration: 200 } }
                    }
                }
            }

            Rectangle {
                anchors.right: parent.right
                anchors.rightMargin: 14
                anchors.verticalCenter: parent.verticalCenter
                width: 260
                height: 32
                radius: Theme.radiusSmall
                color: Qt.rgba(1, 1, 1, 0.06)
                border.color: searchField.activeFocus ? Theme.line2 : "transparent"
                Icon { id: searchIcon; x: 10; anchors.verticalCenter: parent.verticalCenter; name: "search"; size: 16; color: Theme.dim }
                TextField {
                    id: searchField
                    anchors.left: searchIcon.right
                    anchors.leftMargin: 4
                    anchors.right: parent.right
                    anchors.verticalCenter: parent.verticalCenter
                    placeholderText: "Search settings  (Ctrl+F)"
                    placeholderTextColor: Theme.dim
                    color: Theme.text
                    font.pixelSize: Theme.fontSize
                    background: null
                    onTextChanged: { win.pinned = ""; Qt.callLater(win.spy) }
                    Keys.onEscapePressed: { text = ""; page.forceActiveFocus() }
                }
            }
        }

        // Section list.
        Rectangle {
            id: snav
            anchors.top: topbar.bottom
            anchors.bottom: parent.bottom
            width: 220
            color: Theme.panelSolid
            Rectangle { anchors.right: parent.right; width: 1; height: parent.height; color: Theme.line }
            Column {
                x: 10; y: 14
                width: parent.width - 20
                spacing: 0
                Repeater {
                    model: win.nav
                    delegate: Rectangle {
                        id: navItem
                        required property var modelData
                        readonly property bool on: win.current === modelData.id
                        readonly property bool empty: win.emptySections.indexOf(modelData.id) >= 0
                        width: parent.width
                        height: 34
                        radius: Theme.radiusSmall
                        opacity: empty ? 0.35 : 1
                        color: on ? Theme.accentSoft : navMouse.containsMouse ? Qt.rgba(1, 1, 1, 0.05) : "transparent"
                        Row {
                            x: 10
                            anchors.verticalCenter: parent.verticalCenter
                            spacing: 10
                            Icon { name: navItem.modelData.icon; size: 17; color: navItem.modelData.tint; anchors.verticalCenter: parent.verticalCenter }
                            Text {
                                text: navItem.modelData.title
                                color: navItem.on || navMouse.containsMouse ? Theme.text : Theme.muted
                                font.weight: Font.Medium
                                anchors.verticalCenter: parent.verticalCenter
                            }
                        }
                        MouseArea {
                            id: navMouse
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: { win.pinned = ""; win.scrollTo(navItem.modelData.id, true) }
                        }
                    }
                }
            }
        }

        Flickable {
            id: flick
            anchors.top: topbar.bottom
            anchors.bottom: parent.bottom
            anchors.left: snav.right
            anchors.right: parent.right
            clip: true
            contentWidth: width
            contentHeight: inner.height + 120
            boundsBehavior: Flickable.StopAtBounds
            onContentYChanged: win.spy()
            onContentHeightChanged: if (win.pinned !== "") Qt.callLater(() => win.scrollTo(win.pinned, false))
            onHeightChanged: if (win.pinned !== "") Qt.callLater(() => win.scrollTo(win.pinned, false))
            onMovementStarted: win.pinned = ""
            ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded }
            NumberAnimation on contentY {
                id: scrollAnim
                running: false
                duration: 260
                easing.type: Easing.OutCubic
            }

            // Clicking empty space ends a shortcut recording or a text edit.
            MouseArea {
                width: flick.contentWidth
                height: flick.contentHeight
                onPressed: (e) => { page.forceActiveFocus(); e.accepted = false }
            }

            Column {
                id: inner
                x: Math.max(28, (flick.width - width) / 2)
                y: 28
                width: Math.min(720, flick.width - 56)

                Column {
                    id: sections
                    width: parent.width

                    SettingsSection {
                        sectionId: "general"; title: "General"; iconName: "gear"
                        tint: win.navOf(sectionId).tint; tintBg: win.navOf(sectionId).bg
                        onResetRequested: win.resetSection(this)
                        SettingsRow {
                            keys: ["general.launch_at_login"]
                            label: "Launch Recap at login"
                            desc: "Starts the background service so the capture shortcut works right away."
                            Toggle { checked: win.v.general.launch_at_login; onToggled: (c) => win.set("general.launch_at_login", c) }
                        }
                        SettingsRow {
                            keys: ["general.tray_icon"]
                            label: "Show in system tray"
                            keywords: "tray icon panel menu indicator"
                            desc: "An icon in the panel with a menu to capture, record, open History or quit. Needs a panel with tray support; stock GNOME has none."
                            Toggle { checked: win.v.general.tray_icon; onToggled: (c) => win.set("general.tray_icon", c) }
                        }
                        SettingsRow {
                            keys: ["general.toasts"]
                            label: "Toast notifications"; last: true
                            desc: "Short confirmations such as “Copied 1280 × 720”."
                            Toggle { checked: win.v.general.toasts; onToggled: (c) => win.set("general.toasts", c) }
                        }
                    }

                    SettingsSection {
                        id: shortcutsSection
                        sectionId: "shortcuts"; title: "Shortcuts"; iconName: "keyboard"
                        tint: win.navOf(sectionId).tint; tintBg: win.navOf(sectionId).bg
                        // Where the desktop binds them (portal), its keys are the real ones: Recap's
                        // preferred keys only count the first time.
                        resettable: win.systemKeys === null
                        onResetRequested: win.resetSection(this)
                        // The Flatpak on Sway: Recap cannot bind keys from the sandbox, so it shows
                        // the config lines for the keys chosen here.
                        code: AppSettings.manualBindings
                        onCodeCopied: toast.say("Copied the config lines", "copy", "ok")
                        note: AppSettings.manualBindings !== ""
                            ? "Recap can't bind keys from its Flatpak sandbox here. Choose keys below, then add these lines to your compositor's config and reload it."
                            : Qt.platform.os === "windows"
                            ? "Click a shortcut, then press the new keys. <b>Backspace</b> clears it, <b>Esc</b> cancels. "
                              + "Most <b>Win</b> key shortcuts belong to Windows. If <b>Print Screen</b> opens Snipping Tool, "
                              + "turn that off in <a href=\"ms-settings:easeofaccess-keyboard\">Windows Settings</a> › Accessibility › Keyboard."
                            : win.systemKeys === null
                            ? "Click a shortcut, then press the new keys. <b>Backspace</b> clears it, <b>Esc</b> cancels."
                            : AppSettings.shortcutsConfigurable
                            ? "Your desktop manages these shortcuts. Click one to change it in the desktop's shortcut settings."
                            : "Your desktop manages these shortcuts. Change them in its settings (KDE: System Settings › Keyboard › Shortcuts › Recap)."
                        Repeater {
                            // The actions come from Rust (`settings::choices`); the descriptions are this
                            // window's.
                            readonly property var descriptions: ({
                                capture_menu: "Freezes the screens and shows the menu.",
                                screenshot: "Skips the menu and goes straight to region select.",
                                record: "Goes straight to recording area select.",
                                scrolling_capture: "Goes straight to picking the area to scroll. Pressed again while capturing, it finishes."
                            })
                            model: win.choices.shortcuts.map(a => ({ k: a.v, l: a.l, d: descriptions[a.v] || "" }))
                            delegate: SettingsRow {
                                required property var modelData
                                required property int index
                                keys: ["shortcuts." + modelData.k]
                                label: modelData.l
                                desc: modelData.d
                                keywords: "shortcut key " + recorder.combo
                                last: index === win.choices.shortcuts.length - 1
                                Row {
                                    spacing: 10
                                    Row {
                                        visible: recorder.clash !== ""
                                        spacing: 5
                                        anchors.verticalCenter: parent.verticalCenter
                                        Icon { name: "warn"; size: 14; color: Theme.amber; anchors.verticalCenter: parent.verticalCenter }
                                        Text { text: recorder.clash; color: Theme.amber; font.pixelSize: Theme.fontSmall; anchors.verticalCenter: parent.verticalCenter }
                                    }
                                    Row {
                                        visible: recorder.clash === "" && !recorder.managed
                                            && win.takenKeys.indexOf(modelData.k) >= 0
                                        spacing: 5
                                        anchors.verticalCenter: parent.verticalCenter
                                        Icon { name: "warn"; size: 14; color: Theme.amber; anchors.verticalCenter: parent.verticalCenter }
                                        Text { text: "Taken by another app"; color: Theme.amber; font.pixelSize: Theme.fontSmall; anchors.verticalCenter: parent.verticalCenter }
                                    }
                                    KeyRecorder {
                                        id: recorder
                                        managed: win.systemKeys !== null
                                        combo: managed ? (win.systemKeys[modelData.k] || "") : (win.v.shortcuts[modelData.k] || "")
                                        onConfigureRequested: {
                                            if (AppSettings.shortcutsConfigurable) AppSettings.configureShortcuts()
                                            else toast.say("Change it in your desktop's shortcut settings", "keyboard", "info")
                                        }
                                        onChosen: (c) => {
                                            const error = AppSettings.set("shortcuts." + modelData.k, JSON.stringify(c))
                                            if (error.indexOf("Used by") === 0) showClash(error, c)
                                            else if (error !== "") toast.say(error, "warn", "error")
                                            else toast.say(modelData.l + " → " + c, "keyboard", "ok")
                                        }
                                        onCleared: {
                                            win.set("shortcuts." + modelData.k, "")
                                            toast.say(modelData.l + ": shortcut cleared", "keyboard", "ok")
                                        }
                                    }
                                }
                            }
                        }
                    }

                    SettingsSection {
                        sectionId: "capture"; title: "Capture"; iconName: "screenshot"
                        tint: win.navOf(sectionId).tint; tintBg: win.navOf(sectionId).bg
                        onResetRequested: win.resetSection(this)
                        SettingsRow {
                            keys: ["capture.window_snapping"]
                            label: "Window snapping"; desc: "Highlight and select the window under the cursor."
                            Toggle { checked: win.v.capture.window_snapping; onToggled: (c) => win.set("capture.window_snapping", c) }
                        }
                        SettingsRow {
                            keys: ["capture.crosshair_guides"]
                            label: "Crosshair guides"
                            Toggle { checked: win.v.capture.crosshair_guides; onToggled: (c) => win.set("capture.crosshair_guides", c) }
                        }
                        SettingsRow {
                            keys: ["capture.enter_action"]
                            label: "Enter key does"; desc: "What Enter and Done do in Capture & annotate and the Image editor."; last: true
                            keywords: "copy save"
                            Seg {
                                options: win.choices["capture.enter_action"]
                                current: win.v.capture.enter_action
                                onPicked: (x) => win.set("capture.enter_action", x)
                            }
                        }
                    }

                    SettingsSection {
                        sectionId: "annotation"; title: "Annotation"; iconName: "pen"
                        tint: win.navOf(sectionId).tint; tintBg: win.navOf(sectionId).bg
                        onResetRequested: win.resetSection(this)
                        SettingsRow {
                            keys: ["annotation.tool"]
                            label: "Starting tool"
                            keywords: "arrow pen rectangle"
                            Select {
                                options: win.choices["annotation.tool"]
                                current: win.v.annotation.tool
                                onPicked: (x) => win.set("annotation.tool", x)
                            }
                        }
                        SettingsRow {
                            keys: ["annotation.colour"]
                            label: "Starting colour"
                            keywords: "color"
                            Row {
                                spacing: 6
                                Repeater {
                                    model: win.swatchColours
                                    delegate: Rectangle {
                                        required property string modelData
                                        readonly property bool on: win.v.annotation.colour.toLowerCase() === modelData
                                        width: 22; height: 22; radius: 11
                                        color: modelData
                                        border.color: Qt.rgba(1, 1, 1, 0.18)
                                        Rectangle {
                                            visible: parent.on
                                            anchors.centerIn: parent
                                            width: 30; height: 30; radius: 15
                                            color: "transparent"
                                            border.color: Theme.accent2
                                            border.width: 2
                                        }
                                        MouseArea {
                                            anchors.fill: parent
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: win.set("annotation.colour", parent.modelData)
                                        }
                                    }
                                }
                            }
                        }
                        SettingsRow {
                            keys: ["annotation.stroke"]
                            label: "Starting stroke"
                            keywords: "thin medium thick size"
                            Seg {
                                options: win.choices["annotation.stroke"]
                                current: win.v.annotation.stroke
                                onPicked: (x) => win.set("annotation.stroke", x)
                            }
                        }
                        SettingsRow {
                            keys: ["annotation.remember_last_used"]
                            label: "Remember last used"; last: true
                            desc: "Start with the tool, colour and stroke you used last instead of the values above."
                            Toggle { checked: win.v.annotation.remember_last_used; onToggled: (c) => win.set("annotation.remember_last_used", c) }
                        }
                    }

                    SettingsSection {
                        sectionId: "recording"; title: "Recording"; iconName: "video"
                        tint: win.navOf(sectionId).tint; tintBg: win.navOf(sectionId).bg
                        onResetRequested: win.resetSection(this)
                        SettingsRow {
                            keys: ["recording.system_audio"]
                            label: "Record system audio"; desc: "Same toggle as <b>S</b> in the capture menu."
                            keywords: "sound"
                            Toggle { checked: win.v.recording.system_audio; onToggled: (c) => win.set("recording.system_audio", c) }
                        }
                        SettingsRow {
                            keys: ["recording.microphone"]
                            label: "Record microphone"; desc: "Same toggle as <b>M</b> in the capture menu."
                            keywords: "mic voice"
                            Toggle { checked: win.v.recording.microphone; onToggled: (c) => win.set("recording.microphone", c) }
                        }
                        SettingsRow {
                            keys: ["recording.microphone_device"]
                            label: "Microphone"
                            keywords: "device input"
                            Select {
                                options: win.microphones
                                current: win.v.recording.microphone_device
                                onPicked: (x) => win.set("recording.microphone_device", x)
                            }
                        }
                        SettingsRow {
                            keys: ["recording.fps"]
                            label: "Frame rate"
                            keywords: "fps"
                            Seg {
                                options: win.choices["recording.fps"]
                                current: win.v.recording.fps
                                onPicked: (x) => win.set("recording.fps", x)
                            }
                        }
                        SettingsRow {
                            keys: ["recording.countdown"]
                            label: "Countdown before recording"; last: true
                            desc: "3 seconds; click or <b>Space</b> skips it."
                            Toggle { checked: win.v.recording.countdown; onToggled: (c) => win.set("recording.countdown", c) }
                        }
                    }

                    SettingsSection {
                        sectionId: "quick-access"; title: "Quick access"; iconName: "copy"
                        tint: win.navOf(sectionId).tint; tintBg: win.navOf(sectionId).bg
                        onResetRequested: win.resetSection(this)
                        SettingsRow {
                            keys: ["quick_access.show_after_capture"]
                            label: "Show after capture"; desc: "Off: captures are still copied or saved, without a card."
                            Toggle { checked: win.v.quick_access.show_after_capture; onToggled: (c) => win.set("quick_access.show_after_capture", c) }
                        }
                        SettingsRow {
                            keys: ["quick_access.auto_dismiss"]
                            label: "Auto-dismiss cards"
                            keywords: "never seconds"
                            Seg {
                                options: win.choices["quick_access.auto_dismiss"]
                                current: win.v.quick_access.auto_dismiss
                                onPicked: (x) => win.set("quick_access.auto_dismiss", x)
                            }
                        }
                        SettingsRow {
                            keys: ["quick_access.corner"]
                            label: "Corner"
                            keywords: "bottom left right position"
                            Seg {
                                options: win.choices["quick_access.corner"]
                                current: win.v.quick_access.corner
                                onPicked: (x) => win.set("quick_access.corner", x)
                            }
                        }
                        SettingsRow {
                            keys: ["quick_access.play_on_hover"]
                            label: "Play recordings on hover"
                            keywords: "video preview"
                            Toggle { checked: win.v.quick_access.play_on_hover; onToggled: (c) => win.set("quick_access.play_on_hover", c) }
                        }
                        SettingsRow {
                            keys: ["quick_access.gif.fps", "quick_access.gif.width"]
                            label: "GIF defaults"; desc: "Starting values in the Convert to GIF popover."
                            keywords: "fps width frame rate"
                            Row {
                                spacing: 8
                                Seg {
                                    options: win.choices["quick_access.gif.fps"]
                                    current: win.v.quick_access.gif.fps
                                    onPicked: (x) => win.set("quick_access.gif.fps", x)
                                }
                                Seg {
                                    options: win.choices["quick_access.gif.width"]
                                    current: win.v.quick_access.gif.width
                                    onPicked: (x) => win.set("quick_access.gif.width", x)
                                }
                            }
                        }
                        SettingsRow {
                            keys: ["quick_access.gif.loop_forever"]
                            label: "Loop GIFs forever"; last: true
                            keywords: "gif"
                            Toggle { checked: win.v.quick_access.gif.loop_forever; onToggled: (c) => win.set("quick_access.gif.loop_forever", c) }
                        }
                    }

                    SettingsSection {
                        sectionId: "files"; title: "Files"; iconName: "folder"
                        tint: win.navOf(sectionId).tint; tintBg: win.navOf(sectionId).bg
                        onResetRequested: win.resetSection(this)
                        note: "Name placeholders: <tt>{date}</tt> 2026-12-02 · <tt>{time}</tt> 14-32-07 · <tt>{n}</tt> counter. The extension is added for you."
                        Repeater {
                            model: [
                                { k: "files.screenshots_dir", l: "Screenshots folder", f: "screenshots_dir" },
                                { k: "files.recordings_dir", l: "Recordings & GIFs folder", f: "recordings_dir" }
                            ]
                            delegate: SettingsRow {
                                required property var modelData
                                keys: [modelData.k]
                                label: modelData.l
                                keywords: "folder directory location " + win.v.files[modelData.f]
                                Row {
                                    spacing: 8
                                    Text {
                                        anchors.verticalCenter: parent.verticalCenter
                                        width: Math.min(implicitWidth, 260)
                                        text: win.v.files[modelData.f]
                                        color: Theme.muted
                                        font.family: Theme.mono
                                        font.pixelSize: 12
                                        elide: Text.ElideMiddle
                                    }
                                    Btn { text: "Choose…"; onClicked: win.chooseFolder(modelData.k, win.v.files[modelData.f]) }
                                }
                            }
                        }
                        Repeater {
                            model: [
                                { f: "screenshot_pattern", l: "Screenshot file name", ext: "png" },
                                { f: "recording_pattern", l: "Recording file name", ext: "mp4" }
                            ]
                            delegate: SettingsRow {
                                id: patternRow
                                required property var modelData
                                keys: ["files." + modelData.f]
                                property string draft: win.v.files[modelData.f]
                                readonly property string error: AppSettings.check("files." + modelData.f, JSON.stringify(draft))
                                label: modelData.l
                                keywords: "pattern name date time"
                                preview: error !== "" ? error : AppSettings.patternPreview(draft, modelData.ext)
                                bad: error !== ""
                                TextField {
                                    width: 230
                                    height: 30
                                    text: patternRow.draft
                                    color: Theme.text
                                    font.family: Theme.mono
                                    font.pixelSize: 12
                                    selectByMouse: true
                                    background: Rectangle {
                                        radius: 7
                                        color: Theme.panel2
                                        border.color: patternRow.bad ? Theme.red : parent.activeFocus ? Theme.accent : Theme.line2
                                    }
                                    onTextEdited: {
                                        patternRow.draft = text
                                        if (patternRow.error === "") win.set("files." + patternRow.modelData.f, text)
                                    }
                                    // Invalid names are not kept: leaving the field restores the saved one.
                                    onActiveFocusChanged: if (!activeFocus) {
                                        patternRow.draft = Qt.binding(() => win.v.files[patternRow.modelData.f])
                                        text = Qt.binding(() => patternRow.draft)
                                    }
                                    Keys.onReturnPressed: page.forceActiveFocus()
                                    Keys.onEscapePressed: page.forceActiveFocus()
                                }
                            }
                        }
                        SettingsRow {
                            keys: ["files.editor_format"]
                            label: "Editor saves as"
                            keywords: "png jpg jpeg format"
                            Seg {
                                options: win.choices["files.editor_format"]
                                current: win.v.files.editor_format
                                onPicked: (x) => win.set("files.editor_format", x)
                            }
                        }
                        SettingsRow {
                            keys: ["files.jpg_quality"]
                            label: "JPG quality"; last: true
                            keywords: "jpeg compression"
                            Row {
                                spacing: 8
                                Slider {
                                    id: quality
                                    anchors.verticalCenter: parent.verticalCenter
                                    width: 160
                                    from: win.choices["files.jpg_quality"].from; to: win.choices["files.jpg_quality"].to; stepSize: 1
                                    value: win.v.files.jpg_quality
                                    onMoved: win.set("files.jpg_quality", Math.round(value))
                                    background: Rectangle {
                                        x: quality.leftPadding
                                        y: quality.topPadding + quality.availableHeight / 2 - 2
                                        width: quality.availableWidth
                                        height: 4
                                        radius: 2
                                        color: Theme.line2
                                        Rectangle {
                                            width: quality.visualPosition * parent.width
                                            height: parent.height
                                            radius: 2
                                            color: Theme.accent
                                        }
                                    }
                                    handle: Rectangle {
                                        x: quality.leftPadding + quality.visualPosition * (quality.availableWidth - width)
                                        y: quality.topPadding + quality.availableHeight / 2 - 8
                                        width: 16; height: 16; radius: 8
                                        color: "white"
                                    }
                                }
                                Text {
                                    anchors.verticalCenter: parent.verticalCenter
                                    width: 34
                                    horizontalAlignment: Text.AlignRight
                                    text: Math.round(quality.value)
                                    color: Theme.muted
                                    font.family: Theme.mono
                                    font.pixelSize: 12
                                }
                            }
                        }
                    }

                    SettingsSection {
                        sectionId: "text-colour"; title: "Text & colour"; iconName: "ocr"
                        tint: win.navOf(sectionId).tint; tintBg: win.navOf(sectionId).bg
                        onResetRequested: win.resetSection(this)
                        SettingsRow {
                            keys: ["text_colour.ocr_languages"]
                            label: "Grab text languages"; desc: "From installed Tesseract data. More languages are slower."
                            keywords: "ocr " + win.languages.map(l => l[1]).join(" ")
                            // The chosen languages as chips (× removes, one must stay), then a
                            // drop-down with the other installed ones: Tesseract often ships
                            // with a hundred or more.
                            Flow {
                                width: 330
                                spacing: 6
                                layoutDirection: Qt.RightToLeft
                                Select {
                                    implicitWidth: 150
                                    implicitHeight: 26
                                    visible: options.length > 0
                                    placeholder: "Add language…"
                                    options: win.languages
                                        .filter(l => win.v.text_colour.ocr_languages.indexOf(l[0]) < 0)
                                        .map(l => ({ v: l[0], l: l[1] }))
                                    current: undefined
                                    onPicked: (code) => win.set("text_colour.ocr_languages",
                                        win.v.text_colour.ocr_languages.concat([code]))
                                }
                                Repeater {
                                    model: win.v.text_colour.ocr_languages
                                    delegate: Rectangle {
                                        id: chip
                                        required property string modelData
                                        readonly property bool removable: win.v.text_colour.ocr_languages.length > 1
                                        width: chipRow.implicitWidth + 20
                                        height: 26
                                        radius: 13
                                        color: Qt.rgba(63 / 255, 167 / 255, 1, 0.15)
                                        border.color: Qt.rgba(63 / 255, 167 / 255, 1, 0.5)
                                        Row {
                                            id: chipRow
                                            anchors.centerIn: parent
                                            spacing: 5
                                            Text {
                                                text: win.languageName(chip.modelData)
                                                color: Theme.text
                                                font.pixelSize: Theme.fontSmall
                                                anchors.verticalCenter: parent.verticalCenter
                                            }
                                            Icon {
                                                visible: chip.removable
                                                name: "x"; size: 11
                                                color: chipMouse.containsMouse ? Theme.text : Theme.muted
                                                anchors.verticalCenter: parent.verticalCenter
                                            }
                                        }
                                        MouseArea {
                                            id: chipMouse
                                            anchors.fill: parent
                                            hoverEnabled: true
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: {
                                                const cur = win.v.text_colour.ocr_languages
                                                if (cur.length === 1) { toast.say("Keep at least one language", "warn", "info"); return }
                                                win.set("text_colour.ocr_languages", cur.filter(x => x !== chip.modelData))
                                            }
                                        }
                                    }
                                }
                            }
                        }
                        SettingsRow {
                            keys: ["text_colour.colour_format"]
                            label: "Colour format"; desc: "Also changed by the switch in Pick colour."; last: true
                            keywords: "color hex rgb hsl"
                            Seg {
                                options: win.choices["text_colour.colour_format"]
                                current: win.v.text_colour.colour_format
                                onPicked: (x) => win.set("text_colour.colour_format", x)
                            }
                        }
                    }

                    SettingsSection {
                        sectionId: "history"; title: "History"; iconName: "clock"
                        tint: win.navOf(sectionId).tint; tintBg: win.navOf(sectionId).bg
                        onResetRequested: win.resetSection(this)
                        SettingsRow {
                            keys: ["history.limit"]
                            label: "Remember the last"
                            desc: "Older captures leave history first. Pinned captures are always kept. Files on disk are never deleted."
                            keywords: "limit"
                            Seg {
                                options: win.choices["history.limit"]
                                current: win.v.history.limit
                                onPicked: (x) => win.set("history.limit", x)
                            }
                        }
                        SettingsRow {
                            keys: ["history.keep_copied"]
                            label: "Keep captures that were only copied"
                            desc: "Stores a copy in <tt>~/.local/share/recap/history</tt> so they can be found later. Off: only saved files appear in history."
                            Toggle { checked: win.v.history.keep_copied; onToggled: (c) => win.set("history.keep_copied", c) }
                        }
                        SettingsRow {
                            label: "Open history"; desc: "Recent captures, with copy, save, edit and drag-out."; last: true
                            Btn { iconName: "external"; text: "Open"; onClicked: History.show() }
                        }
                    }

                    SettingsSection {
                        sectionId: "about"; title: "About"; iconName: "info"; resettable: false
                        tint: win.navOf(sectionId).tint; tintBg: win.navOf(sectionId).bg
                        SettingsRow {
                            label: "Recap " + AppSettings.version
                            desc: "Screenshot, screen recording and annotation tool for Linux."
                            keywords: "version"
                        }
                        SettingsRow {
                            label: "Settings file"
                            desc: "<tt>" + AppSettings.settingsPath + "</tt>"
                            keywords: "toml config"
                            Btn {
                                iconName: "external"; text: "Open"
                                onClicked: {
                                    AppSettings.writeFile()
                                    if (!Qt.openUrlExternally(AppSettings.fileUrl(AppSettings.settingsPath)))
                                        toast.say("No app to open the settings file", "warn", "error")
                                }
                            }
                        }
                        SettingsRow {
                            label: "Reset all settings"; last: true
                            desc: "Shortcuts, folders and defaults go back to how Recap shipped."
                            Btn { iconName: "restart"; text: "Reset all…"; danger: true; onClicked: resetAll.open() }
                        }
                    }
                }
            }
        }

        // Reset all asks first.
        Popup {
            id: resetAll
            anchors.centerIn: parent
            width: 380
            padding: 20
            modal: true
            focus: true
            T.Overlay.modal: Rectangle { color: Qt.rgba(0, 0, 0, 0.5) }
            background: Rectangle { radius: Theme.radius; color: Theme.panel2; border.color: Theme.line2 }
            onOpened: cancelReset.forceActiveFocus()
            contentItem: Column {
                spacing: 6
                Text { text: "Reset all settings?"; color: Theme.text; font.pixelSize: 15; font.weight: Font.DemiBold }
                Text {
                    width: parent.width
                    bottomPadding: 12
                    text: "Shortcuts, folders and every default go back to how Recap shipped. Your captures are not touched."
                    color: Theme.muted
                    wrapMode: Text.Wrap
                    lineHeight: 1.3
                }
                Row {
                    anchors.right: parent.right
                    spacing: 8
                    Btn { id: cancelReset; text: "Cancel"; onClicked: resetAll.close() }
                    Btn {
                        text: "Reset all"; danger: true
                        onClicked: {
                            AppSettings.resetAll()
                            resetAll.close()
                            toast.say("All settings reset", "restart", "ok")
                        }
                    }
                }
            }
        }

        Toast { id: toast }
    }
}
