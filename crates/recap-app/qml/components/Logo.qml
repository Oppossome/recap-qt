import QtQuick
import QtQuick.Shapes
import Recap

// The Recap mark (`.logo` in shared.css): a rainbow rounded square with a hole.
Item {
    width: 22; height: 22
    Shape {
        anchors.fill: parent
        ShapePath {
            strokeColor: "transparent"
            fillGradient: ConicalGradient {
                centerX: 11; centerY: 11; angle: 210
                GradientStop { position: 0.0; color: "#7c6cff" }
                GradientStop { position: 0.2; color: "#ff6b9a" }
                GradientStop { position: 0.4; color: "#ffb02e" }
                GradientStop { position: 0.6; color: "#3ddc97" }
                GradientStop { position: 0.8; color: "#3fa7ff" }
                GradientStop { position: 1.0; color: "#7c6cff" }
            }
            PathRectangle { x: 0; y: 0; width: 22; height: 22; radius: 7 }
        }
    }
    Rectangle { anchors.centerIn: parent; width: 10; height: 10; radius: 5; color: Theme.panelSolid }
}
