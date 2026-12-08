import StreamAgentsCore
import StreamAgentsUI
import SwiftUI

/// A written conversation.
///
/// Nothing is transcribed and nothing is spoken, so no call is joined. Everything between
/// hearing a question and answering it is the same as on a call: the same instructions, the
/// same knowledge, the same skills and the same tools running on this phone. What is new in
/// writing is that the reply shows its working, with Stream's AI components: the agent's
/// reasoning as it thinks, each tool call as it runs, and a question when a tool asks first.
struct ChatView: View {
    let agent: String

    @StateObject private var state: AgentSessionState

    private static let starters = [
        "Where is order A-1042?",
        "Can I return order A-1043?",
        "I'd like a refund for order A-1042",
    ]

    init(agent: String) {
        self.agent = agent
        _state = StateObject(
            wrappedValue: AgentSessionState.create {
                var options = SessionOptions()
                options.tools = Demo.tools
                return try await Demo.agents.agent(agent).sessions.create(options)
            }
        )
    }

    var body: some View {
        AgentSessionView(
            state: state,
            suggestions: Self.starters,
            componentFactory: DemoSessionComponentFactory()
        )
        .onDisappear {
            Task { await state.close() }
        }
    }
}

/// Customizes `AgentSessionView` for the demo: order-specific empty state, reply rating actions,
/// and a text-only composer (dictation enabled, photo attachments disabled).
private final class DemoSessionComponentFactory: AgentSessionComponentFactory {
    func makeEmptyView() -> some View {
        ContentUnavailableView(
            "Ask about an order",
            systemImage: "shippingbox",
            description: Text("Orders A-1042 and A-1043 are on this account.")
        )
    }

    func makeMessageList(
        state: AgentSessionState,
        ui: AIUIHost<NoAIUIRenderers>?,
        showToolCalls: Bool?
    ) -> some View {
        MessageList(
            state: state,
            ui: ui,
            actions: [.rate],
            showToolCalls: showToolCalls,
            componentFactory: self
        )
    }

    @ViewBuilder
    func makeReplyActions(params: ReplyActionsParams) -> some View {
        if let actions = params.actions {
            AIReplyActionsView(text: params.text, actions: actions)
        }
    }

    func makeMessageComposer(state: AgentSessionState) -> some View {
        MessageComposer(state: state, enableAttachments: false)
    }
}
