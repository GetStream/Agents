//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import PhotosUI
import StreamCore
import SwiftUI

/// Presents the system photo picker, to pick up to ten photos, and attaches them in the order
/// they were picked.
@available(iOS 16.0, macOS 13.0, *)
struct PhotoLibraryPicker: ViewModifier {
    @Binding var isPresented: Bool
    let composerState: MessageComposerState

    @StateObject private var photoLibrary = PhotoLibraryService()
    // What the picker shows as selected while it's open. It's cleared once the photos are handed over.
    @State private var selection: [PhotosPickerItem] = []
    @State private var photosFailed = false

    func body(content: Content) -> some View {
        content
            .photosPicker(
                isPresented: $isPresented,
                selection: $selection,
                maxSelectionCount: 10,
                // Numbers each photo in the order it's picked, the order it's attached in.
                selectionBehavior: .ordered,
                matching: .images,
                // Without a library, picked items have no identifier to find their asset by.
                photoLibrary: .shared()
            )
            .onChange(of: selection) { newItems in
                guard !newItems.isEmpty else { return }

                selection = []
                Task {
                    if await !composerState.addPhotos(newItems, from: photoLibrary) {
                        photosFailed = true
                    }
                }
            }
            .alert(L10n.Composer.photosFailedTitle, isPresented: $photosFailed) {} message: {
                Text(L10n.Composer.photosFailedMessage)
            }
    }
}

@available(iOS 15.0, macOS 12.0, *)
extension View {
    /// The system photo picker, where there is one: iOS 16 and later.
    @ViewBuilder
    func photoLibraryPicker(isPresented: Binding<Bool>, composerState: MessageComposerState) -> some View {
        if #available(iOS 16, *) {
            modifier(PhotoLibraryPicker(isPresented: isPresented, composerState: composerState))
        } else {
            self
        }
    }
}
