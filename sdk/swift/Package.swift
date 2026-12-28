// swift-tools-version:5.9
import PackageDescription

let package = Package(
    name: "Levelrail",
    platforms: [.macOS(.v12), .iOS(.v15)],
    products: [.library(name: "Levelrail", targets: ["Levelrail"])],
    targets: [
        .target(name: "Levelrail"),
        .testTarget(name: "LevelrailTests", dependencies: ["Levelrail"]),
    ]
)
