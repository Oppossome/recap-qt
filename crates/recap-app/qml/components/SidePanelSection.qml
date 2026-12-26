import QtQuick
import Recap

// A section of the Editor's and Trimmer's side panels, with a line under it.
Column {
    default property alias content: inner.data
    // Space between the rows.
    property alias gap: inner.spacing
    // Faded and disabled.
    property bool dimmed: false

    width: parent ? parent.width - 1 : 0
    x: 1
    opacity: dimmed ? 0.35 : 1
    enabled: !dimmed
    Column {
        id: inner
        x: 18
        width: parent.width - 36
        topPadding: 16
        bottomPadding: 16
        spacing: 0
    }
    Rectangle { width: parent.width; height: 1; color: Theme.line }
}
