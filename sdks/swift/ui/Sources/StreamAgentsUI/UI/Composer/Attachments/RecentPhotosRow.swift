//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI
import UIKit

/// The camera, then the most recent photos, each selectable as an attachment.
@available(iOS 15.0, macOS 12.0, *)
struct RecentPhotosRow: View {
    @ObservedObject var composerState: MessageComposerState
    @ObservedObject var photoLibrary: PhotoLibraryService
    let onCamera: () -> Void

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.images) private var images
    @Injected(\.aiAppearance.tokens.layout) private var layout

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: layout.spacingSm) {
                Button {
                    onCamera()
                } label: {
                    AttachmentTile {
                        images.attachmentPickerCamera
                            .fontWeightIfAvailable(.semibold)
                            .foregroundStyle(Color(colors.attachmentPickerTileIcon))
                    }
                }
                .tint(Color(colors.attachmentPickerTileIcon))
                .disabled(!UIImagePickerController.isSourceTypeAvailable(.camera))
                
                ForEach(photoLibrary.recentAssets, id: \.localIdentifier) { asset in
                    RecentPhotoThumbnail(
                        asset: asset,
                        service: photoLibrary,
                        isSelected: composerState.selectedAssetURLs[asset.localIdentifier] != nil
                    ) { change in
                        switch change {
                        case .select(let attachment):
                            composerState.selectAsset(assetID: asset.localIdentifier, attachment: attachment)
                        case .deselect:
                            composerState.deselectAsset(assetID: asset.localIdentifier)
                        case .failed:
                            composerState.deselectAsset(assetID: asset.localIdentifier)
                        }
                    }
                }
            }
            .padding(.horizontal, layout.spacingMd)
        }
    }
}
