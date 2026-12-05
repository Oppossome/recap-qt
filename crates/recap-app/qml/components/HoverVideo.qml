import QtQuick
import QtMultimedia

// A recording playing on a hovered card (FEATURES › 05 › Card): muted, looping. Loaded on
// demand, so cards still work where Qt Multimedia is missing.
Item {
    id: root
    property string source

    VideoOutput {
        id: out
        anchors.fill: parent
        fillMode: VideoOutput.PreserveAspectCrop
    }
    MediaPlayer {
        source: root.source
        videoOutput: out
        loops: MediaPlayer.Infinite
        Component.onCompleted: play()
    }
}
