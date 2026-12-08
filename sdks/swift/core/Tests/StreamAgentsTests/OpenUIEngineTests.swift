import StreamAgentsCore
import Testing

@testable import StreamAgentsOpenUI
@testable import StreamAgentsUI

/// The OpenUI replies of a conversation, which its host's engine keeps up to date.
@MainActor
@Suite struct OpenUIEngineTests {
    /// The card's root arrives mid-reply, so from then on the reply has a view following it,
    /// which SwiftUI doesn't always hand the rest of the reply. The engine, asked for the view of
    /// the finished reply, brings the reply up to date itself.
    @Test func aCardWhoseRootArrivedMidReplyGetsTheRestWithoutItsView() async throws {
        guard #available(iOS 17.0, macOS 14.0, *) else { return }
        let host = AIUIHost { OpenUIRenderer() } send: { _ in }
        let engine = OpenUIEngine(library: .openUIChat, host: host, toolProvider: HostToolProvider(host: host))
        let written = #"root = Card([header, intro])"# + "\n" + #"header = CardHeader("Kaneo", "Cliffside kitchen")"#
        let runtime = try #require(
            engine.view(for: MessagePart.UI(format: "openui", content: written, isStreaming: true), messageID: "m1")
        ).runtime
        #expect(!Self.shown(by: runtime).contains("TextContent"))

        let finished = written + "\n" + #"intro = TextContent("Open until 22:00.")"#
        _ = engine.view(for: MessagePart.UI(format: "openui", content: finished, isStreaming: false), messageID: "m1")

        #expect(await until(5) { Self.shown(by: runtime).contains("TextContent") })
        #expect(!runtime.isStreaming)
    }

    // The components the reply's card shows, as its runtime evaluated them.
    @available(iOS 17.0, macOS 14.0, *)
    private static func shown(by runtime: OpenUIRuntime) -> [String] {
        runtime.root.map { elements(in: .element($0)) } ?? []
    }

    @available(iOS 17.0, macOS 14.0, *)
    private static func elements(in value: OpenUIValue) -> [String] {
        switch value {
        case .element(let node): [node.typeName] + node.props.values.flatMap(elements(in:))
        case .array(let items): items.flatMap(elements(in:))
        case .object(let object): object.values.flatMap(elements(in:))
        default: []
        }
    }
}
