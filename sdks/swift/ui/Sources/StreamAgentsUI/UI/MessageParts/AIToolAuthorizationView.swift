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
/// It asks with the factory's ``AgentSessionComponentFactory/makeToolAuthorization(options:)``, a
/// ``ToolAuthorizationCard`` by default. To ask in your own design, return yours there.
@available(iOS 15.0, macOS 12.0, *)
public struct AIToolAuthorizationView<Factory: AgentSessionComponentFactory>: View {
    var factory: Factory
    var call: ToolCall
    var state: AgentSessionState

    /// - Parameters:
    ///   - factory: The component factory rendering the sign-in prompt.
    ///   - call: The tool call that may wait for a sign-in.
    ///   - state: The conversation that signs the person in, or declines it.
    public init(
        factory: Factory = DefaultAgentSessionComponentFactory<NoAIUIRenderers>.shared,
        call: ToolCall,
        state: AgentSessionState
    ) {
        self.factory = factory
        self.call = call
        self.state = state
    }

    public var body: some View {
        if call.status == .awaitingAuthorization, let authorization = call.authorization, let url = authorization.url {
            let id = call.id
            let state = state
            factory.makeToolAuthorization(
                options: ToolAuthorizationOptions(
                    call: call,
                    authorization: authorization,
                    onConnect: { state.connectTool(id, url: url) },
                    onDecline: { state.declineToolAuthorization(id) }
                )
            )
        }
    }
}
