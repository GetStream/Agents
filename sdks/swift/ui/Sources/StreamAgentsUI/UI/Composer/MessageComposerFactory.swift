//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import SwiftUI

/// A factory protocol that controls which views are rendered inside ``MessageComposer``.
///
/// `MessageComposerFactory` gives you five independent extension points, each backed by
/// a default implementation so you only need to override the slots you want to change:
///
/// | Slot | Default |
/// |------|---------|
/// | Leading (left of the input field) | ``AddAttachmentsButton`` |
/// | Input (the text field area) | ``MessageComposerInputView`` |
/// | Input trailing (inside the field, while it is empty) | ``SpeechToTextButton`` |
/// | Trailing (right of the input field) | `EmptyView` |
/// | Picker (attachment sheet) | `MessageComposerPickerView` |
///
/// ## Creating a custom factory
///
/// Conform to `MessageComposerFactory`, override only the methods you need,
/// and pass your factory to ``MessageComposer``:
///
/// ```swift
/// final class MyComposerFactory: MessageComposerFactory {
///     // Override just the leading button — everything else stays at its default.
///     func makeLeadingComposerView(options: MessageComposerLeadingViewOptions) -> some View {
///         Button {
///             options.onTap()
///         } label: {
///             Image(systemName: "paperclip")
///                 .padding(10)
///                 .background(.ultraThinMaterial, in: Circle())
///         }
///     }
/// }
///
/// MessageComposer(state: state, viewFactory: MyComposerFactory())
/// ```
///
/// All five `make*` methods have default implementations provided by the protocol
/// extension on `MessageComposerFactory`, so conforming types are free to override none,
/// some, or all of them.
@available(iOS 15.0, macOS 12.0, *)
@MainActor
public protocol MessageComposerFactory {
    /// The view type returned by ``makeLeadingComposerView(options:)``.
    associatedtype LeadingComposerViewType: View
    /// Returns the view rendered to the left of the input field.
    ///
    /// The default implementation renders ``AddAttachmentsButton``, whose menu offers the camera,
    /// the photo library and the chat options. Return `AddAttachmentsButton(onTap: options.onTap)`
    /// to open the attachment sheet instead.
    /// - Parameter options: What the button can open: the attachment sheet, the camera, the photo
    ///   library, and the chat options.
    func makeLeadingComposerView(options: MessageComposerLeadingViewOptions) -> LeadingComposerViewType

    /// The view type returned by ``makeTrailingComposerView(options:)``.
    associatedtype TrailingComposerViewType: View
    /// Returns the view rendered to the right of the input field.
    ///
    /// The default implementation returns `EmptyView`. Override to add a custom action
    /// button, a mode toggle, or any other control.
    /// - Parameter options: Reserved for future configuration; currently empty.
    func makeTrailingComposerView(options: MessageComposerTrailingViewOptions) -> TrailingComposerViewType

    /// The view type returned by ``makeComposerInputView(options:)``.
    associatedtype ComposerInputViewType: View
    /// Returns the central input view that contains the text field, send button, and
    /// optional speech-to-text control.
    ///
    /// The default implementation renders ``MessageComposerInputView``.
    /// Replace this to take full control of the text-entry surface, while keeping
    /// the rest of the composer chrome intact.
    /// - Parameter options: Composer state, generating state, send and stop callbacks.
    func makeComposerInputView(options: MessageComposerInputViewOptions) -> ComposerInputViewType

    /// The view type returned by ``makeComposerInputTrailingView(options:)``.
    associatedtype ComposerInputTrailingViewType: View
    /// Returns the view rendered inside the text field, after the text, while the field
    /// is empty and no response is generating. It gives way to the send button once there
    /// is text, and to the stop button while a response is generating.
    ///
    /// The default implementation renders ``SpeechToTextButton``, which dictates into the
    /// field. Return `EmptyView` to leave dictation out.
    /// - Parameter options: Composer state and speech handler.
    func makeComposerInputTrailingView(options: MessageComposerInputTrailingViewOptions) -> ComposerInputTrailingViewType

    /// The view type returned by ``makeComposerPickerView(options:)``.
    associatedtype ComposerPickerViewType: View
    /// Returns the view presented in the attachment picker sheet, which
    /// ``MessageComposerLeadingViewOptions/onTap`` and ``MessageComposerState/sheetShown`` open.
    ///
    /// The default implementation renders the built-in `MessageComposerPickerView` which
    /// shows recent photos, a camera option, and the chat-option chips.
    /// - Parameter options: The shared ``MessageComposerState``.
    func makeComposerPickerView(options: MessageComposerPickerViewOptions) -> ComposerPickerViewType
}

@available(iOS 15.0, macOS 12.0, *)
public extension MessageComposerFactory {
    func makeLeadingComposerView(options: MessageComposerLeadingViewOptions) -> some View {
        AddAttachmentsButton(options: options)
    }

    func makeTrailingComposerView(options: MessageComposerTrailingViewOptions) -> some View {
        EmptyView()
    }

    func makeComposerInputView(options: MessageComposerInputViewOptions) -> some View {
        MessageComposerInputView(
            composerState: options.composerState,
            speechHandler: options.speechHandler,
            trailingView: makeComposerInputTrailingView(
                options: .init(
                    composerState: options.composerState,
                    speechHandler: options.speechHandler
                )
            ),
            onMessageSend: options.onMessageSend,
            onStopGenerating: options.onStopGenerating
        )
    }

    func makeComposerInputTrailingView(options: MessageComposerInputTrailingViewOptions) -> some View {
        SpeechToTextButton(
            speechHandler: options.speechHandler
        ) { newText in
            options.composerState.text = newText
        }
    }

    func makeComposerPickerView(options: MessageComposerPickerViewOptions) -> some View {
        MessageComposerPickerView(composerState: options.composerState)
    }
}

/// The default ``MessageComposerFactory`` used when no custom factory is provided.
///
/// Supports optional placeholder text and toggles for attachments and voice dictation.
/// Pass `DefaultMessageComposerFactory.shared` explicitly or omit the `viewFactory` argument on
/// ``MessageComposer`` — both are equivalent.
@available(iOS 15.0, macOS 12.0, *)
public final class DefaultMessageComposerFactory: MessageComposerFactory {
    public static let shared = DefaultMessageComposerFactory()

    public let placeholder: String?
    public let enableAttachments: Bool
    public let enableVoiceDictation: Bool

    public init(
        placeholder: String? = nil,
        enableAttachments: Bool = true,
        enableVoiceDictation: Bool = true
    ) {
        self.placeholder = placeholder
        self.enableAttachments = enableAttachments
        self.enableVoiceDictation = enableVoiceDictation
    }

    @ViewBuilder
    public func makeLeadingComposerView(options: MessageComposerLeadingViewOptions) -> some View {
        if enableAttachments {
            AddAttachmentsButton(options: options)
        }
    }

    public func makeComposerInputView(options: MessageComposerInputViewOptions) -> some View {
        MessageComposerInputView(
            composerState: options.composerState,
            speechHandler: options.speechHandler,
            trailingView: makeComposerInputTrailingView(
                options: .init(
                    composerState: options.composerState,
                    speechHandler: options.speechHandler
                )
            ),
            placeholder: placeholder,
            onMessageSend: options.onMessageSend,
            onStopGenerating: options.onStopGenerating
        )
    }

    @ViewBuilder
    public func makeComposerInputTrailingView(options: MessageComposerInputTrailingViewOptions) -> some View {
        if enableVoiceDictation {
            SpeechToTextButton(speechHandler: options.speechHandler) { newText in
                options.composerState.text = newText
            }
        }
    }
}
