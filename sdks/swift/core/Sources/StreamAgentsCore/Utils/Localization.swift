//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

@available(iOS 15.0, macOS 12.0, *)
enum L10n {
    enum Failure {
        static var offline: String {
            localized("failure.offline", comment: "Shown when the device has no network, so the assistant can't be reached.")
        }

        static var busy: String {
            localized("failure.busy", comment: "Shown when the assistant's service is overloaded or briefly down.")
        }

        static var tooLarge: String {
            localized("failure.too_large", comment: "Shown when a message, with its photos, is too large to send.")
        }

        static var generic: String {
            localized("failure.generic", comment: "Shown when something else went wrong talking to the assistant.")
        }
    }

    private static func localized(_ key: String, comment: StaticString) -> String {
        AIAppearance.localizationProvider(key, "Localizable")
    }
}
