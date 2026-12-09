//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation
import UniformTypeIdentifiers

extension MessageAttachment {
    // The type of its content, from its media type or else its extension.
    var contentType: UTType? {
        if let mimeType, let type = UTType(mimeType: mimeType) {
            return type
        }
        return pathExtension.flatMap { UTType(filenameExtension: $0) }
    }

    private var pathExtension: String? {
        [name, url?.lastPathComponent]
            .compactMap { $0 }
            .map { ($0 as NSString).pathExtension }
            .first { !$0.isEmpty }
    }

    var displayName: String {
        if let name, !name.isEmpty {
            return name
        }
        if let file = url?.lastPathComponent, !file.isEmpty, file != "/" {
            return file
        }
        return kind == .image ? L10n.Attachment.image : L10n.Attachment.file
    }

    // Its type and size, such as "PDF · 2.4 MB".
    var details: String {
        let type = (pathExtension ?? contentType?.preferredFilenameExtension)?.uppercased()
        let formattedSize = size.map { ByteCountFormatter.string(fromByteCount: $0, countStyle: .file) }
        switch (type, formattedSize) {
        case let (type?, size?):
            return L10n.Attachment.details(type, size)
        case let (type?, nil):
            return type
        case let (nil, size?):
            return size
        case (nil, nil):
            return ""
        }
    }
}
