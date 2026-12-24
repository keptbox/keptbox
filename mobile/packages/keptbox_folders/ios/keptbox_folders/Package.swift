// swift-tools-version: 5.9

import PackageDescription

// keptbox_folders on iOS. KeptboxFoldersCore has no Flutter in it, so its tests run on the Mac:
// ../core_tests (swift test there).
let package = Package(
    name: "keptbox_folders",
    platforms: [
        .iOS("15.0")
    ],
    products: [
        .library(name: "keptbox-folders", targets: ["keptbox_folders"])
    ],
    dependencies: [
        .package(name: "FlutterFramework", path: "../FlutterFramework")
    ],
    targets: [
        .target(name: "KeptboxFoldersCore"),
        .target(
            name: "keptbox_folders",
            dependencies: [
                "KeptboxFoldersCore",
                .product(name: "FlutterFramework", package: "FlutterFramework"),
            ],
            resources: [
                .process("PrivacyInfo.xcprivacy")
            ]
        ),
    ]
)
