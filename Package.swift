// swift-tools-version:6.0
import PackageDescription

// The Swift SDK, whose sources are in sdks/swift/core and sdks/swift/voice. The manifest is at
// the root of the repository because that is the only place SwiftPM looks for it: an app adds
// this repository's URL, and each `vX.Y.Z` tag of the repo is a release of it.
let package = Package(
    name: "stream-agents",
    // iOS 15 is the floor. The session state is an ObservableObject rather than @Observable,
    // which would have made it iOS 17, and nothing else here or in the Stream SDKs needs more.
    // iOS only, because Stream Video is, and Stream Chat's macOS build does not compile under
    // Swift 6.
    platforms: [.iOS(.v15)],
    // Two products of one package. `StreamAgents` is every app's: the conversation comes off the
    // session socket, and a text session's channel opens on Stream Chat as the user `setUser`
    // named. `StreamAgentsVoice` is for an app that talks to an agent too: `VoiceSession` joins
    // the agent's call on Stream Video, so only an app that takes it links Stream Video.
    products: [
        .library(name: "StreamAgents", targets: ["StreamAgents"]),
        .library(name: "StreamAgentsVoice", targets: ["StreamAgentsVoice"]),
    ],
    // The views are Stream Chat's AI components (StreamChatAI, in the same stream-chat-swift
    // package), and `AgentTransport` connects their `AIConversation` to a session. 5.17 is the
    // first stream-chat-swift whose StreamChatAI builds with Xcode 26 over SwiftPM.
    // StreamCore is what Chat and Video stand on: the generated client runs on its runtime, as
    // theirs does, and `User` and `RawJSON` are its own.
    dependencies: [
        .package(url: "https://github.com/GetStream/stream-core-swift.git", from: "0.13.0"),
        .package(url: "https://github.com/GetStream/stream-chat-swift", from: "5.17.0"),
        .package(url: "https://github.com/GetStream/stream-video-swift", from: "1.54.0"),
    ],
    targets: [
        .target(
            name: "StreamAgents",
            dependencies: [
                .product(name: "StreamCore", package: "stream-core-swift"),
                .product(name: "StreamChat", package: "stream-chat-swift"),
                .product(name: "StreamChatAI", package: "stream-chat-swift"),
            ],
            path: "sdks/swift/core/Sources/StreamAgents"
        ),
        .target(
            name: "StreamAgentsVoice",
            dependencies: [
                "StreamAgents",
                .product(name: "StreamVideo", package: "stream-video-swift"),
            ],
            path: "sdks/swift/voice/Sources/StreamAgentsVoice"
        ),
        // One test target for both: the voice tests stand on the fake router and fixtures the
        // core tests define.
        .testTarget(
            name: "StreamAgentsTests",
            dependencies: [
                "StreamAgents",
                "StreamAgentsVoice",
                .product(name: "StreamChatAI", package: "stream-chat-swift"),
            ],
            path: "sdks/swift/core/Tests/StreamAgentsTests"
        ),
    ]
)
