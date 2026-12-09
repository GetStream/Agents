import Foundation
import StreamAgentsCore
@testable import StreamAgentsUI
import Testing

/// When `AgentSessionView` offers its suggestions over the composer.
@MainActor
@Suite struct SessionSuggestionsTests {
    private let suggestions = ["What makes a good empty state?", "Which contrast ratios should text meet?"]

    /// The suggestions go once the person types or attaches something, and come back once the
    /// draft is empty again while the conversation still is.
    @Test func suggestionsHideWhileTheDraftHoldsTextOrAttachments() {
        let draft = MessageComposerState()
        #expect(draft.showsSuggestions(suggestions, hasMessages: false))

        draft.text = "How should I lay out a"
        #expect(!draft.showsSuggestions(suggestions, hasMessages: false), "typing")
        draft.text = ""
        #expect(draft.showsSuggestions(suggestions, hasMessages: false), "text deleted")

        let photo = AttachmentLocation(url: URL(fileURLWithPath: "/photos/flowers.jpg"), isTemporary: false)
        draft.appendAttachment(photo)
        #expect(!draft.showsSuggestions(suggestions, hasMessages: false), "a photo attached")
        draft.text = "What's in this photo?"
        draft.clearAfterSending()
        #expect(draft.showsSuggestions(suggestions, hasMessages: false), "draft cleared")

        draft.appendAttachment(photo)
        draft.removeAttachment(photo.url)
        #expect(draft.showsSuggestions(suggestions, hasMessages: false), "the photo removed")
    }

    @Test func suggestionsShowOnlyBeforeTheConversationStarts() {
        let draft = MessageComposerState()
        #expect(!draft.showsSuggestions(suggestions, hasMessages: true))
        #expect(!draft.showsSuggestions([], hasMessages: false))
    }
}
