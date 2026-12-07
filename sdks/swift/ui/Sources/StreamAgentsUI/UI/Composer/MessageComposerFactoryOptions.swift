//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

/// Configuration passed to ``MessageComposerFactory/makeLeadingComposerView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public struct MessageComposerLeadingViewOptions {
    /// Called when the user taps the leading button to open the attachment picker.
    public var onTap: () -> Void

    public init(onTap: @escaping () -> Void) {
        self.onTap = onTap
    }
}

/// Configuration passed to ``MessageComposerFactory/makeTrailingComposerView(options:)``.
///
/// Currently empty; reserved for future additions.
@available(iOS 15.0, macOS 12.0, *)
public struct MessageComposerTrailingViewOptions {
    public init() {}
}

/// Configuration passed to ``MessageComposerFactory/makeComposerInputView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public struct MessageComposerInputViewOptions {
    /// The shared view model that holds text, attachments, and chat-option state.
    public var viewModel: AIComposerViewModel
    /// The shared speech handler owned by ``MessageComposer``. Passing it through options
    /// rather than letting ``AIComposerInputView`` own it keeps the handler alive at the
    /// outermost view level, preventing identity resets when the input area is recreated.
    public var speechHandler: SpeechHandler
    /// Called with the composed ``MessageData`` when the user taps send.
    public var onMessageSend: (MessageData) -> Void
    /// Called when the user taps the stop-generating button. `nil` if stopping is not
    /// supported by the host.
    public var onStopGenerating: (() -> Void)?

    public init(
        viewModel: AIComposerViewModel,
        speechHandler: SpeechHandler,
        onMessageSend: @escaping (MessageData) -> Void,
        onStopGenerating: (() -> Void)? = nil
    ) {
        self.viewModel = viewModel
        self.speechHandler = speechHandler
        self.onMessageSend = onMessageSend
        self.onStopGenerating = onStopGenerating
    }
}

/// Configuration passed to ``MessageComposerFactory/makeComposerInputTrailingView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public struct MessageComposerInputTrailingViewOptions {
    /// The shared view model; the default dictation button writes its transcript to `text`.
    public var viewModel: AIComposerViewModel
    /// The shared speech handler owned by ``MessageComposer``.
    public var speechHandler: SpeechHandler

    public init(viewModel: AIComposerViewModel, speechHandler: SpeechHandler) {
        self.viewModel = viewModel
        self.speechHandler = speechHandler
    }
}

/// Configuration passed to ``MessageComposerFactory/makeComposerPickerView(options:)``.
@available(iOS 15.0, macOS 12.0, *)
public struct MessageComposerPickerViewOptions {
    /// The shared view model used to read and write attachment and chat-option state.
    public var viewModel: AIComposerViewModel

    public init(viewModel: AIComposerViewModel) {
        self.viewModel = viewModel
    }
}
