//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

/// Configuration passed to ``MessageComposerFactory/makeLeadingComposerView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public final class MessageComposerLeadingViewOptions {
    /// Called when the user taps the leading button to open the attachment picker.
    public let onTap: () -> Void

    public init(onTap: @escaping () -> Void) {
        self.onTap = onTap
    }
}

/// Configuration passed to ``MessageComposerFactory/makeTrailingComposerView(options:)``.
///
/// Currently empty; reserved for future additions.
@available(iOS 15.0, macOS 12.0, *)
public final class MessageComposerTrailingViewOptions {
    public init() {}
}

/// Configuration passed to ``MessageComposerFactory/makeComposerInputView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public final class MessageComposerInputViewOptions {
    /// The shared state holding text, attachments, and chat-option state.
    public let composerState: MessageComposerState
    /// The shared speech handler owned by ``MessageComposer``. Passing it through options
    /// rather than letting ``MessageComposerInputView`` own it keeps the handler alive at the
    /// outermost view level, preventing identity resets when the input area is recreated.
    public let speechHandler: SpeechHandler
    /// Called with the composed ``MessageData`` when the user taps send.
    public let onMessageSend: (MessageData) -> Void
    /// Called when the user taps the stop-generating button. `nil` if stopping is not
    /// supported by the host.
    public let onStopGenerating: (() -> Void)?

    public init(
        composerState: MessageComposerState,
        speechHandler: SpeechHandler,
        onMessageSend: @escaping (MessageData) -> Void,
        onStopGenerating: (() -> Void)? = nil
    ) {
        self.composerState = composerState
        self.speechHandler = speechHandler
        self.onMessageSend = onMessageSend
        self.onStopGenerating = onStopGenerating
    }
}

/// Configuration passed to ``MessageComposerFactory/makeComposerInputTrailingView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public final class MessageComposerInputTrailingViewOptions {
    /// The shared composer state; the default dictation button writes its transcript to `text`.
    public let composerState: MessageComposerState
    /// The shared speech handler owned by ``MessageComposer``.
    public let speechHandler: SpeechHandler

    public init(composerState: MessageComposerState, speechHandler: SpeechHandler) {
        self.composerState = composerState
        self.speechHandler = speechHandler
    }
}

/// Configuration passed to ``MessageComposerFactory/makeComposerRecordingView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public final class MessageComposerRecordingViewOptions {
    /// The shared speech handler owned by ``MessageComposer``. Read its
    /// ``SpeechHandler/audioLevel`` on a timeline to show the microphone's level.
    public let speechHandler: SpeechHandler
    /// When dictation started recording.
    public let startedAt: Date
    /// Stops dictating and puts the text back to what it was before dictation started.
    public let onCancel: () -> Void

    public init(speechHandler: SpeechHandler, startedAt: Date, onCancel: @escaping () -> Void) {
        self.speechHandler = speechHandler
        self.startedAt = startedAt
        self.onCancel = onCancel
    }
}

/// Configuration passed to ``MessageComposerFactory/makeComposerPickerView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public final class MessageComposerPickerViewOptions {
    /// The shared composer state used to read and write attachment and chat-option state.
    public let composerState: MessageComposerState

    public init(composerState: MessageComposerState) {
        self.composerState = composerState
    }
}
