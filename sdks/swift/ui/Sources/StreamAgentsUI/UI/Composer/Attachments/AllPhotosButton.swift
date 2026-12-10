//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// Opens the full photo library to pick up to ten photos.
@available(iOS 16.0, macOS 13.0, *)
struct AllPhotosButton: View {
    let composerState: MessageComposerState

    @State private var isPresented = false

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.tokens.layout) private var layout

    var body: some View {
        let padding = EdgeInsets(top: layout.spacingXs, leading: layout.spacingSm, bottom: layout.spacingXs, trailing: layout.spacingSm)
        let background = Color(colors.attachmentPickerButtonBackground)
        Button {
            isPresented = true
        } label: {
            Text(L10n.Composer.buttonAllPhotos)
                .padding(padding)
                .background(background)
                .clipShape(Capsule())
        }
        .modifier(PhotoLibraryPicker(isPresented: $isPresented, composerState: composerState))
    }
}
