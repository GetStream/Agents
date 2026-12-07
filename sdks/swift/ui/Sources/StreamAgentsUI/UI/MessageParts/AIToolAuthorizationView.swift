//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import SwiftUI

/// Asks the person to sign in at the provider a tool call needs, with the sign-in it carries
/// (status `awaitingAuthorization`, with an `authorization`). Connect opens the sign-in page
/// with the `signIn` the `AgentSessionState` was made with, such as
/// ``AIWebAuthentication/signIn(callbackURLScheme:)``. Once the provider has answered, the router
/// carries the call on. It shows only while the call waits, so it can sit under every tool call:
///
/// ```swift
/// AIToolCallView(part: call)
/// AIToolAuthorizationView(call: call, state: state)
/// ```
///
/// It asks with the view factory's
/// ``AIConversationViewFactory/makeToolAuthorizationView(options:)``, an
/// ``AIToolAuthorizationCard`` by default. To ask in your own design, return yours there.
@available(iOS 15.0, macOS 12.0, *)
public struct AIToolAuthorizationView<Factory: AIConversationViewFactory>: View {
    var viewFactory: Factory
    var call: ToolCall
    var state: AgentSessionState

    /// - Parameters:
    ///   - viewFactory: The view that asks for the sign-in.
    ///   - call: The tool call that may wait for a sign-in.
    ///   - state: The conversation that signs the person in, or declines it.
    public init(
        viewFactory: Factory = DefaultAIConversationViewFactory.shared,
        call: ToolCall,
        state: AgentSessionState
    ) {
        self.viewFactory = viewFactory
        self.call = call
        self.state = state
    }

    public var body: some View {
        if call.status == .awaitingAuthorization, let authorization = call.authorization, let url = authorization.url {
            let id = call.id
            let state = state
            viewFactory.makeToolAuthorizationView(
                options: AIToolAuthorizationViewOptions(
                    call: call,
                    authorization: authorization,
                    connect: { state.connectTool(id, url: url) },
                    decline: { state.declineToolAuthorization(id) }
                )
            )
        }
    }
}
