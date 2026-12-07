//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import SwiftUI

@available(iOS 15.0, macOS 12.0, *)
public extension StreamingReasoningView {
    /// Shows a reasoning step: its thinking, with "Thought for 12s" once it is done.
    ///
    /// In an ``AIConversationView`` that was told the agent is thinking, the first step of the
    /// reply takes over from that thinking: its seconds count from when the question was asked.
    init(
        part: MessagePart.Reasoning,
        footnote: String? = nil,
        font: Font? = nil
    ) {
        self.init(
            text: part.text,
            isThinking: part.isStreaming,
            duration: part.duration,
            footnote: footnote,
            font: font
        )
        stepID = part.id
    }
}
