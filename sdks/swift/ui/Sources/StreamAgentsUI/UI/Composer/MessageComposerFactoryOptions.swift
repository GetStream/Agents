//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

/// Configuration passed to ``MessageComposerFactory/makeLeadingComposerView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public final class MessageComposerLeadingViewOptions {
    /// Opens the attachment sheet, which ``MessageComposerFactory/makeComposerPickerView(options:)``
    /// fills.
    public let onTap: () -> Void
    /// Opens the camera, or nil where the device has none.
    public let onCamera: (() -> Void)?
    /// Opens the system photo picker, or nil before iOS 16, which has none.
    public let onPhotos: (() -> Void)?
    /// The chat options a message can be sent with, such as Think harder. Each runs its own
    /// action.
    public let chatOptions: [ChatOption]

    public init(
        onTap: @escaping () -> Void,
        onCamera: (() -> Void)? = nil,
        onPhotos: (() -> Void)? = nil,
        chatOptions: [ChatOption] = []
    ) {
        self.onTap = onTap
        self.onCamera = onCamera
        self.onPhotos = onPhotos
        self.chatOptions = chatOptions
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

/// Configuration passed to ``MessageComposerFactory/makeComposerPickerView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public final class MessageComposerPickerViewOptions {
    /// The shared composer state used to read and write attachment and chat-option state.
    public let composerState: MessageComposerState

    public init(composerState: MessageComposerState) {
        self.composerState = composerState
    }
}
