import StreamAgentsCore
import Testing

@testable import StreamAgentsA2UI
@testable import StreamAgentsUI

// A reply's card as the agent writes it: its surface, then its components.
private let surfaceMessage = #"{"version":"1.0","createSurface":{"surfaceId":"order","catalogId":"getstream.io:app-catalog"}}"#
private let componentsMessage = #"{"version":"1.0","updateComponents":{"surfaceId":"order","components":[{"id":"root","component":"Text","text":"NS-1051"}]}}"#
private let card = surfaceMessage + "\n" + componentsMessage

private func document(_ content: String, isStreaming: Bool) -> MessagePart.UI {
    MessagePart.UI(format: "a2ui", content: content, isStreaming: isStreaming, version: "1.0")
}

// The reply the engine shows for `content`, as a row of the conversation asks for it.
@MainActor
private func reply(showing content: String, isStreaming: Bool, in engine: A2UIEngine) throws -> A2UIReply {
    try #require(engine.view(for: document(content, isStreaming: isStreaming), messageID: "m1")).reply
}

// The ids of the components the card shows.
@MainActor
private func components(of reply: A2UIReply) -> [String] {
    reply.processor.existingSurfaceViewModel("order")?.definition.map { Array($0.components.keys) } ?? []
}

/// The A2UI replies of a conversation, which its host's engine keeps up to date.
@MainActor
@Suite struct A2UIEngineTests {
    private let host = AIUIHost { A2UIRenderer() } send: { _ in }

    /// The card's surface arrives mid-reply, so from then on the reply has a view following it,
    /// which SwiftUI doesn't always hand the rest of the reply. The engine, asked for the view of
    /// the finished reply, brings the reply up to date itself.
    @Test func aCardWhoseSurfaceArrivedMidReplyGetsItsComponentsWithoutItsView() async throws {
        let engine = A2UIEngine(renderer: A2UIRenderer(), host: host)
        let shown = try reply(showing: surfaceMessage + "\n" + #"{"version":"1.0","updateComp"#, isStreaming: true, in: engine)
        #expect(components(of: shown) == [])

        _ = engine.view(for: document(card, isStreaming: false), messageID: "m1")

        #expect(await until(5) { components(of: shown) == ["root"] })
        #expect(!shown.isStreaming)
    }
}

/// One reply's card, which follows the reply's text as the agent writes it.
@MainActor
@Suite struct A2UIReplyTests {
    private let host = AIUIHost { A2UIRenderer() } send: { _ in }

    /// The engine and the reply's view both bring the reply up to date, so a copy queued before
    /// the view applied a newer one can come after it. It is text the reply already went past.
    @Test func anOlderCopyLeavesTheFinishedCard() throws {
        let shown = try reply(showing: card, isStreaming: false, in: A2UIEngine(renderer: A2UIRenderer(), host: host))
        #expect(components(of: shown) == ["root"])

        shown.update(source: surfaceMessage + "\n" + #"{"version":"1.0","upd"#, isStreaming: true)

        #expect(shown.surfaceIds == ["order"])
        #expect(components(of: shown) == ["root"])
        #expect(!shown.isStreaming)
    }

    /// Text that doesn't carry on from the last, even shorter, is the reply written again, not an
    /// older copy of it.
    @Test func aRewrittenReplyStartsItsCardAgain() throws {
        let shown = try reply(showing: card, isStreaming: false, in: A2UIEngine(renderer: A2UIRenderer(), host: host))
        let rewritten = #"{"version":"1.0","updateComponents":{"surfaceId":"order","components":[{"id":"root","component":"Text","text":"NS-9"}]}}"#

        shown.update(source: surfaceMessage + "\n" + rewritten, isStreaming: false)

        let root = shown.processor.existingSurfaceViewModel("order")?.definition?.component("root")
        #expect(root?.property("text") as? String == "NS-9")
    }
}
