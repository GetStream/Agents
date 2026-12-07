//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

// What a row of an ``AIConversationView`` of `AIMessage`s shows, made by its view factory: a
// person's message, or a reply and the actions under it. A reply with generated UI shows it, in
// its type, after its steps in place of its text.
@available(iOS 15.0, macOS 12.0, *)
struct AIConversationRow<Factory: AIConversationViewFactory, Generated: View>: View {
    let entry: AIConversationEntry
    let factory: Factory
    // The conversation the list shows, which answers tool calls' questions and offers what the
    // person can do with the message.
    let state: AgentSessionState?
    let actions: AIConversationActions
    let generated: Generated?

    // Whether the reply's answer is still being written out, which its actions wait for so they
    // do not move down with it. `nil` when its view does not say.
    @State private var isWriting: Bool?

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @EnvironmentObject private var ratings: AIRatings
    @Injected(\.aiAppearance.tokens.layout) private var layout

    var body: some View {
        if let message = entry.message {
            if message.role == .user {
                factory.makeUserMessageView(
                    options: AIUserMessageViewOptions(
                        message: message,
                        text: message.text,
                        attachments: entry.sentAttachments.isEmpty ? message.attachments : entry.sentAttachments
                    )
                )
            } else {
                VStack(alignment: .leading, spacing: layout.spacingXs) {
                    factory.makeAssistantMessageView(
                        options: AIAssistantMessageViewOptions(
                            message: message,
                            text: generated == nil ? message.text : "",
                            isGenerating: message.isGenerating,
                            parts: message.steps,
                            attachments: message.attachments,
                            state: state
                        )
                    )
                    if let generated {
                        generated
                    }
                    if showsActions(under: message) {
                        factory.makeReplyActionsView(
                            options: AIReplyActionsViewOptions(
                                message: message,
                                text: message.text,
                                isLatestReply: entry.isLatestReply,
                                actions: replyActions(for: message)
                            )
                        )
                        .transition(.opacity)
                    }
                }
                .onPreferenceChange(AnswerWritingKey.self) { writing in
                    guard writing != isWriting else { return }
                    withAnimation(reduceMotion ? nil : .easeOut(duration: 0.2)) {
                        isWriting = writing
                    }
                }
            }
        } else if let pending = entry.pending {
            factory.makeUserMessageView(
                options: AIUserMessageViewOptions(message: nil, text: pending.text, attachments: pending.attachments)
            )
        }
    }

    // Whether a reply is finished and its answer, its text, attachments or generated UI, is
    // written out.
    private func showsActions(under message: AIMessage) -> Bool {
        let hasAnswer = !message.text.isEmpty || !message.attachments.isEmpty || generated != nil
        return !message.isGenerating && hasAnswer && isWriting != true
    }

    // What the person can do with a finished reply: rate it, and ask the latest one's question
    // again, which the agent answers after it: the router writes no reply in place of another.
    private func replyActions(for reply: AIMessage) -> AIReplyActions? {
        guard let state, !actions.isEmpty else { return nil }
        var onRegenerate: (@MainActor () -> Void)?
        if actions.contains(.regenerate), entry.isLatestReply, !state.status.isBusy,
            let question = state.messages.last(where: { $0.role == .user })
        {
            onRegenerate = { state.createResponse(question.text) }
        }
        var onRate: (@MainActor (AIMessageRating?) -> Void)?
        if actions.contains(.rate) {
            onRate = { [ratings] rating in ratings.rate(reply.id, rating) }
        }
        return AIReplyActions(rating: ratings[reply.id], onRegenerate: onRegenerate, onRate: onRate)
    }
}
