//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCoreUI
import SwiftUI

@available(iOS 15.0, macOS 12.0, *)
extension AIAppearance {
    /// Fonts of the AI components, derived from the shared ``DesignSystemTokens``.
    ///
    /// They read the tokens lazily, so change the tokens before the first read.
    @MainActor
    public final class Fonts {
        private let fonts: DesignSystemTokens.Fonts
        private let layout: DesignSystemTokens.Layout

        // MARK: - Composer

        /// The text field.
        public lazy var composerInput: Font = fonts.body
        /// The icons of the attachment, dictation and stop-generating buttons, which keep their
        /// size so they fit their buttons.
        public lazy var composerIcon: Font = .system(size: layout.iconSizeMd)
        /// The weight of the send button's arrow, which is scaled to fit the button.
        public lazy var composerSendButtonIcon: Font = .system(size: layout.iconSizeMd, weight: .semibold)
        /// The chips of the selected chat option and of the message being edited.
        public lazy var composerChatOption: Font = fonts.footnoteBold
        public lazy var chatOptionTitle: Font = fonts.headline
        public lazy var chatOptionDescription: Font = fonts.subheadline
        public lazy var suggestion: Font = fonts.subheadline

        // MARK: - Attachment Picker

        /// The icon of a photo's tile that couldn't load.
        public lazy var attachmentPickerTileFailureIcon: Font = fonts.title2.weight(.semibold)
        /// The icon of a tile's badge, such as its check mark or its remove button.
        public lazy var attachmentBadgeIcon: Font = .system(size: layout.iconSizeXs, weight: .bold)

        // MARK: - Message

        public lazy var codeBlockLanguage: Font = fonts.caption1.monospaced()
        public lazy var chartTitle: Font = fonts.headline
        /// The shares written on a pie chart.
        public lazy var chartAnnotation: Font = fonts.caption1

        // MARK: - Message Parts

        /// Reasoning, tool calls and tool approvals, unless a view is given its own font.
        public lazy var messagePart: Font = fonts.subheadline
        /// The note under the open reasoning.
        public lazy var reasoningFootnote: Font = fonts.caption1
        /// The chevron that opens and closes the reasoning.
        public lazy var reasoningDisclosure: Font = fonts.caption1.weight(.semibold)
        /// A tool call's title in `ToolCallsPanel`.
        public lazy var toolCallTitle: Font = fonts.footnote.weight(.medium)
        /// A tool call's outcome and duration.
        public lazy var toolCallDetail: Font = fonts.caption1
        /// A tool call's retry action in `ToolCallsPanel`.
        public lazy var toolCallAction: Font = fonts.caption1.weight(.semibold)
        /// The agent's reason and what allowing a tool call shares.
        public lazy var toolApprovalMessage: Font = fonts.footnote
        /// The note when an answer could not be sent.
        public lazy var toolApprovalFailure: Font = fonts.caption1

        // MARK: - Sources

        /// The title of a citation chip in `SourcesRow`.
        public lazy var sourceTitle: Font = fonts.caption1.weight(.medium)
        /// The host label and icon of a citation chip in `SourcesRow`.
        public lazy var sourceHost: Font = fonts.caption1

        // MARK: - Conversation

        /// A message the person sent.
        public lazy var userMessage: Font = fonts.body
        /// The icons of the buttons under a reply, such as copy and regenerate.
        public lazy var messageAction: Font = fonts.subheadline
        /// The arrow of the button that scrolls to the end of the conversation.
        public lazy var conversationScrollButton: Font = fonts.bodyBold

        // MARK: - Session

        /// The title of `DefaultSessionEmptyState`.
        public lazy var sessionEmptyTitle: Font = fonts.title3.weight(.semibold)
        /// The subtitle of `DefaultSessionEmptyState` and label of `DefaultSessionConnectingState`.
        public lazy var sessionEmptySubtitle: Font = fonts.subheadline
        /// The icon of `SessionErrorState`.
        public lazy var sessionErrorIcon: Font = fonts.title2.weight(.medium)
        /// The title of `SessionErrorState`.
        public lazy var sessionErrorTitle: Font = fonts.headline
        /// The description of `SessionErrorState`.
        public lazy var sessionErrorMessage: Font = fonts.subheadline
        /// The retry button of `SessionErrorState`.
        public lazy var sessionErrorButton: Font = fonts.subheadline.weight(.semibold)
        /// The title of `OfflineBanner`.
        public lazy var sessionBannerTitle: Font = fonts.subheadline.weight(.semibold)
        /// The message of `OfflineBanner`.
        public lazy var sessionBannerMessage: Font = fonts.caption1
        /// The retry button of `OfflineBanner`.
        public lazy var sessionBannerAction: Font = fonts.caption1.weight(.semibold)
        /// The status and error text in `DefaultSessionFooter`.
        public lazy var sessionFooterText: Font = fonts.footnote
        /// The retry action in `DefaultSessionFooter`.
        public lazy var sessionFooterAction: Font = fonts.footnoteBold

        // MARK: - Voice

        /// The status label beneath `VoiceIndicator`.
        public lazy var voiceStatus: Font = fonts.subheadline.weight(.medium)
        /// The live speech caption in `VoiceCaptions`.
        public lazy var voiceCaption: Font = fonts.subheadline
        /// The inline error message in `VoiceView`.
        public lazy var voiceError: Font = fonts.footnote
        /// The icons on buttons in `VoiceControls`.
        public lazy var voiceControlIcon: Font = .system(size: layout.iconSizeMd, weight: .semibold)
        /// The label on the start button in `VoiceControls`.
        public lazy var voiceControlLabel: Font = fonts.headline

        // MARK: - Message Attachments

        /// The icon of a file's type, such as PDF.
        public lazy var attachmentIcon: Font = fonts.subheadline
        public lazy var attachmentName: Font = fonts.subheadlineBold
        /// A file's type and size.
        public lazy var attachmentDetails: Font = fonts.caption1

        public nonisolated init(tokens: DesignSystemTokens = DesignSystemTokens()) {
            fonts = tokens.fonts
            layout = tokens.layout
        }
    }
}
