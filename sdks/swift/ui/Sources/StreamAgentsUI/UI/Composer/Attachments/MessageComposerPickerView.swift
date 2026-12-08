//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

@available(iOS 15.0, macOS 12.0, *)
struct MessageComposerPickerView: View {
    @ObservedObject var composerState: MessageComposerState

    @StateObject private var photoLibrary = PhotoLibraryService()
    @State private var cameraPresented = false
    @State private var photosFailed = false

    @Injected(\.aiAppearance.tokens.layout) private var layout

    var body: some View {
        VStack(spacing: layout.spacingMd) {
            if #available(iOS 16, *) {
                HStack {
                    Spacer()
                    AllPhotosButton { items in
                        Task {
                            if await !composerState.addPhotos(items, from: photoLibrary) {
                                photosFailed = true
                            }
                        }
                    }
                }
                .padding(layout.spacingMd)
            }
            RecentPhotosRow(composerState: composerState, photoLibrary: photoLibrary) {
                cameraPresented = true
            }
            Spacer()
            if !composerState.chatOptions.isEmpty {
                Divider()

                ChatOptionsList(options: composerState.chatOptions)
            }
        }
        .task {
            await photoLibrary.prepare(limit: 10)
        }
        .fullScreenCover(isPresented: $cameraPresented) {
            CameraPicker(isPresented: $cameraPresented) { result in
                composerState.appendAttachment(result)
            }
        }
        .alert(L10n.Composer.photosFailedTitle, isPresented: $photosFailed) {} message: {
            Text(L10n.Composer.photosFailedMessage)
        }
    }
}
