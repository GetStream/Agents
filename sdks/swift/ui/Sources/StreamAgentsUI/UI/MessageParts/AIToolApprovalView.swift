//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import SwiftUI

/// Asks the person whether a tool call may run, with the question it carries (status
/// `awaitingApproval`, with an `approval`). It shows only while the call waits, so it can sit
/// under every tool call:
///
/// ```swift
/// AIToolCallView(part: call)
/// AIToolApprovalView(call: call, state: state)
/// ```
///
/// To ask in your own design, pass the content. It gets the question, with whether the answer
/// is on its way or failed, and a closure that answers:
///
/// ```swift
/// AIToolApprovalView(call: call, state: state) { approval, decide in
///     MyApprovalCard(title: approval.title, busy: approval.isSending, onAllow: { decide(true) }, onDecline: { decide(false) })
/// }
/// ```
@available(iOS 15.0, macOS 12.0, *)
public struct AIToolApprovalView<Content: View>: View {
    var call: ToolCall
    var state: AgentSessionState
    var content: (ToolApproval, @escaping @MainActor @Sendable (Bool) -> Void) -> Content

    public init(
        call: ToolCall,
        state: AgentSessionState,
        @ViewBuilder content: @escaping (
            _ approval: ToolApproval,
            _ decide: @escaping @MainActor @Sendable (_ allowed: Bool) -> Void
        ) -> Content
    ) {
        self.call = call
        self.state = state
        self.content = content
    }

    public var body: some View {
        if call.status == .awaitingApproval, let approval = call.approval {
            let id = call.id
            let state = state
            content(approval) { allowed in state.decideTool(id, allowed: allowed) }
        }
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension AIToolApprovalView where Content == AIToolApprovalCard {
    /// Asks with `AIToolApprovalCard`.
    init(call: ToolCall, state: AgentSessionState, font: Font? = nil) {
        self.init(call: call, state: state) { approval, decide in
            AIToolApprovalCard(approval: approval, font: font, decide: decide)
        }
    }
}
