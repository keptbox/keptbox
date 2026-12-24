// swift-tools-version: 5.9

import PackageDescription

// The tests of KeptboxFoldersCore, on the Mac: `swift test` here. Sources/KeptboxFoldersCore is a link to
// the plugin's own sources, so what is tested is what the app runs.
let package = Package(
    name: "KeptboxFoldersCoreTests",
    platforms: [.macOS(.v13)],
    targets: [
        .target(name: "KeptboxFoldersCore"),
        .testTarget(name: "KeptboxFoldersCoreTests", dependencies: ["KeptboxFoldersCore"]),
    ]
)
