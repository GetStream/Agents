import StreamAgentsCore

extension AgentSessionState {
    /// The same conversation carried on over a call: `voice.start()` puts the agent on the
    /// session's call and joins it, and `voice.hangUp()` takes it back to writing. `close()`
    /// leaves the call too. A preview's voice is a `VoiceState.preview()`.
    public var voice: VoiceState {
        if let voice = voiceSlot?.voice as? VoiceState { return voice }
        let voice =
            isPreview
            ? VoiceState.preview()
            : VoiceState(
                createVoiceSession: { [weak self] in
                    guard let self else { throw CancellationError() }
                    return try VoiceSession(try await self.sessionOnCall())
                },
                onLeave: { [weak self] in await self?.callLeft() })
        keep(voice)
        return voice
    }

    /// A state with no session behind it, for SwiftUI previews and UI tests, whose voice is
    /// `voice`.
    ///
    /// - Parameter reply: How the agent answers a question: its reply is written a word at a
    ///   time after a moment's thinking, and `interrupt()` stops it. Nil answers nothing.
    public static func preview(
        messages: [AIMessage] = PreviewChat.messages,
        status: ThinkingStatus = .idle,
        activeToolCalls: [ToolCall] = [],
        connection: SessionConnectionState = .ready,
        isOffline: Bool? = nil,
        voice: VoiceState,
        reply: (@MainActor (String) async throws -> String)? = PreviewChat.reply,
        onSend: @escaping @MainActor (String) -> Void = { _ in },
        onStop: @escaping @MainActor () -> Void = {},
        onRetry: @escaping @MainActor () -> Void = {}
    ) -> AgentSessionState {
        let state = preview(
            messages: messages, status: status, activeToolCalls: activeToolCalls, connection: connection,
            isOffline: isOffline, reply: reply, onSend: onSend, onStop: onStop, onRetry: onRetry)
        state.keep(voice)
        return state
    }

    private func keep(_ voice: VoiceState) {
        voiceSlot = (voice, { [weak voice] in await voice?.close() })
    }
}
