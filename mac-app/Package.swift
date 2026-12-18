// swift-tools-version: 6.0
// ChromiumGo for macOS (darwin): native SwiftUI/AppKit browser shell (tabs,
// omnibox, Retina viewport) talking GoDeep-style AF_UNIX UILink IPC to the
// pure-Go `chromiumgo-engine` process. Zero third-party dependencies.
import PackageDescription

let package = Package(
    name: "ChromiumGoMac",
    platforms: [.macOS(.v14)],
    products: [
        .library(name: "ChromiumGoKit", targets: ["ChromiumGoKit"]),
        .executable(name: "ChromiumGo", targets: ["ChromiumGoApp"]),
        .executable(name: "chromiumgo-checks", targets: ["ChromiumGoChecks"]),
    ],
    dependencies: [],
    targets: [
        .target(
            name: "ChromiumGoKit",
            path: "Sources/ChromiumGoKit"
        ),
        .executableTarget(
            name: "ChromiumGoApp",
            dependencies: ["ChromiumGoKit"],
            path: "Sources/ChromiumGoApp"
        ),
        .executableTarget(
            name: "ChromiumGoChecks",
            dependencies: ["ChromiumGoKit"],
            path: "Sources/ChromiumGoChecks"
        ),
    ]
)
