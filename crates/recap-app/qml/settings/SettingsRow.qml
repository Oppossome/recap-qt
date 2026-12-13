import QtQuick
import Recap

// One setting (`.row` in 07-settings.html): label and description on the left, the
// control on the right. Hidden when it does not match the search.
Item {
    id: row
    property string label
    property string desc
    // Extra words the search matches (e.g. option names).
    property string keywords
    // A line under the label in mono, e.g. a file-name preview; `bad` colours it red.
    property string preview
    property bool bad: false
    property bool last: false
    // The settings the control writes, keyed like settings.toml (`files.jpg_quality`).
    // When the system configuration fixes one (managed.toml), the control is locked.
    // A switch or a segmented choice for one setting, instead of a control of its own.
    property string toggle
    property string choice
    property var keys: toggle !== "" ? [toggle] : choice !== "" ? [choice] : []
    readonly property bool managed: Window.window && Window.window.isManaged
        ? keys.some(k => Window.window.isManaged(k)) : false
    default property alias control: ctl.data

    readonly property string query: Window.window ? Window.window.query : ""
    readonly property string sectionTitle: parent && parent.sectionTitle ? parent.sectionTitle : ""
    readonly property bool matches: query === ""
        || (label + " " + desc + " " + keywords + " " + sectionTitle).toLowerCase().indexOf(query) >= 0

    visible: matches
    width: parent ? parent.width : 0
    height: visible ? Math.max(56, body.implicitHeight + 20, ctl.childrenRect.height + 20) : 0

    Column {
        id: body
        anchors.left: parent.left
        anchors.leftMargin: 16
        anchors.right: ctl.left
        anchors.rightMargin: 16
        anchors.verticalCenter: parent.verticalCenter
        spacing: 2
        Text {
            width: parent.width
            text: row.label
            color: Theme.text
            font.pixelSize: Theme.fontSize
            font.weight: Font.Medium
            wrapMode: Text.Wrap
        }
        Text {
            visible: row.desc !== ""
            width: parent.width
            text: row.desc
            textFormat: Text.StyledText
            color: Theme.dim
            font.pixelSize: Theme.fontSmall
            wrapMode: Text.Wrap
        }
        Text {
            visible: row.preview !== ""
            width: parent.width
            topPadding: 2
            text: row.preview
            color: row.bad ? Theme.danger : Theme.dim
            font.family: Theme.mono
            font.pixelSize: 11
            elide: Text.ElideMiddle
        }
        Row {
            visible: row.managed
            topPadding: 2
            spacing: 5
            Icon { name: "info"; size: 12; color: Theme.accent2; anchors.verticalCenter: parent.verticalCenter }
            Text {
                text: "Set by your system configuration"
                color: Theme.accent2
                font.pixelSize: Theme.fontSmall
                anchors.verticalCenter: parent.verticalCenter
            }
        }
    }

    Item {
        id: ctl
        anchors.right: parent.right
        anchors.rightMargin: 16
        anchors.verticalCenter: parent.verticalCenter
        width: childrenRect.width
        height: childrenRect.height
        enabled: !row.managed
        opacity: row.managed ? 0.45 : 1
        Loader {
            active: row.toggle !== ""
            sourceComponent: Toggle {
                checked: Window.window.get(row.toggle)
                onToggled: (c) => Window.window.set(row.toggle, c)
            }
        }
        Loader {
            active: row.choice !== ""
            sourceComponent: Seg {
                options: Window.window.choices[row.choice]
                current: Window.window.get(row.choice)
                onPicked: (x) => Window.window.set(row.choice, x)
            }
        }
    }

    Rectangle {
        visible: !row.last
        anchors.bottom: parent.bottom
        width: parent.width
        height: 1
        color: Theme.line
    }
}
