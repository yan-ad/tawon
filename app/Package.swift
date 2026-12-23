// swift-tools-version: 6.2
import PackageDescription

let package = Package(
    name: "TawonApp",
    platforms: [
        .macOS(.v26)
    ],
    products: [
        .executable(name: "TawonApp", targets: ["TawonApp"])
    ],
    targets: [
        .executableTarget(
            name: "TawonApp",
            path: "Sources/TawonApp",
            swiftSettings: [
                .swiftLanguageMode(.v6)
            ]
        )
    ]
)
