//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// The default leading button for ``MessageComposer``.
///
/// Renders a circular `+` icon. Made with ``init(options:)``, as the
/// ``MessageComposerFactory/makeLeadingComposerView(options:)`` default implementation makes it,
/// it opens a menu: the camera, where there is one, the photo library, then the chat options.
/// Made with ``init(onTap:)``, or before iOS 16, it opens the attachment sheet instead. Supply
/// your own factory method to replace it.
@available(iOS 15.0, macOS 12.0, *)
public struct AddAttachmentsButton: View {
    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.fonts) private var fonts
    @Injected(\.aiAppearance.images) private var images
    @Injected(\.aiAppearance.tokens.layout) private var layout

    private let options: MessageComposerLeadingViewOptions

    /// A button that opens the attachment sheet.
    public init(onTap: @escaping () -> Void) {
        self.init(options: .init(onTap: onTap))
    }

    /// A button that opens a menu of what `options` offers, or the attachment sheet when it
    /// offers no photo picker.
    public init(options: MessageComposerLeadingViewOptions) {
        self.options = options
    }

    public var body: some View {
        if let onPhotos = options.onPhotos {
            Menu {
                Section {
                    if let onCamera = options.onCamera {
                        Button(action: onCamera) {
                            Label { Text(L10n.Composer.camera) } icon: { images.attachmentPickerCamera }
                        }
                    }
                    Button(action: onPhotos) {
                        Label { Text(L10n.Composer.photos) } icon: { images.attachmentPickerPhotos }
                    }
                }
                Section {
                    ForEach(options.chatOptions) { option in
                        Button {
                            withAnimation {
                                option.action()
                            }
                        } label: {
                            // In a menu, the second text is the item's subtitle.
                            Text(option.title)
                            Text(option.description)
                            Image(systemName: option.icon)
                        }
                    }
                }
            } label: {
                icon
            }
            .accessibilityLabel(L10n.Composer.addAttachments)
        } else {
            Button(action: options.onTap) {
                icon
            }
            .accessibilityLabel(L10n.Composer.addAttachments)
        }
    }

    private var icon: some View {
        images.composerAddAttachment
            .font(fonts.composerIcon)
            .foregroundStyle(Color(colors.composerAttachmentButtonIcon))
            .frame(width: layout.iconSizeMd, height: layout.iconSizeMd)
            .padding(layout.buttonPaddingYLg)
            .background(
                Circle()
                    .fill(Color(colors.composerAttachmentButtonBackground))
                    .elevation(light: layout.lightElevation1, dark: layout.darkElevation1)
            )
            .overlay(Circle().strokeBorder(Color(colors.composerBorder)))
            .contentShape(Circle())
    }
}
