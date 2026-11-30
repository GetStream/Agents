import Foundation
import Testing

// Not @testable: this file sees only what an app sees, so an initializer that is not public
// fails to build here.
import StreamAgents

/// What an app builds for a SwiftUI preview, from the public API alone.
@Suite struct PreviewTests {
    @Test func aConversationBuiltForAPreviewShowsAsTheMessagesAKeptOneWould() throws {
        var conversation = Conversation()
        conversation.turns = [
            Turn(
                id: "q1", speaker: .participant(Participant(userID: "jlahey", name: "Jim")),
                text: "Where is order 1042?"),
            Turn(
                id: "a1", speaker: .agent, text: "On its way.",
                ui: TurnUI(content: "root = Card([])\n"),
                steps: [
                    .reasoning(TurnStep.Reasoning(id: "r1", text: "Look the order up", duration: 1)),
                    .toolCall(TurnStep.ToolCall(id: "c1", name: "lookup_order", status: .completed)),
                ],
                isDone: true),
        ]

        let messages = TurnMessage.messages(of: conversation, userID: "jlahey", isConnected: true)

        #expect(messages.map(\.isAgentReply) == [false, true])
        #expect(messages[1].isGenerating == false)
        let steps = try messages[1].steps.map {
            try JSONDecoder().decode([String: RawJSON].self, from: $0.payload)
        }
        #expect(messages[1].steps.map(\.type) == ["ai_reasoning", "ai_tool_call"])
        #expect(steps[0]["status"] == .string("completed"))
        #expect(steps[0]["duration_ms"] == .number(1000))
        #expect(steps[1]["name"] == .string("lookup_order"))
        #expect(steps[1]["status"] == .string("completed"))
        #expect(messages[1].reasoning == ["r1": "Look the order up"])
        #expect(messages[1].customData["ai_ui"]?["status"] == .string("complete"))
        #expect(messages[1].customData["ai_ui"]?["format"] == .string("openui"))
    }

    @Test func aParticipantBuiltForAPreviewShowsTheirNameOrElseTheirID() {
        #expect(Participant(userID: "jlahey", name: "Jim").display == "Jim")
        #expect(Participant(userID: "jlahey").display == "jlahey")
    }

    @Test func aSessionBuiltForAPreviewIsALiveTextSessionUnlessSaidOtherwise() {
        let page = Page(items: [Session(id: "s1", title: "Order 1042", description: "Billing")])

        #expect(page.hasMore == false)
        #expect(page.nextCursor == nil)
        #expect(page.items[0].title == "Order 1042")
        #expect(page.items[0].description == "Billing")
        #expect(page.items[0].state == .live)
        #expect(page.items[0].modality == .text)
        #expect(page.items[0].isText)
        #expect(page.items[0].conversationID.isEmpty, "kept in no channel until given one")
    }
}
