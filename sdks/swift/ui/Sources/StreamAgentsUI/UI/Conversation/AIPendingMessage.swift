//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

// A message the person sent that is not in the conversation yet, such as while its attachments
// upload. AIConversationView shows it as theirs straight away. The first message of theirs that
// arrives after it takes its place, keeping its attachments, and the list does not move.
@available(iOS 15.0, macOS 12.0, *)
struct AIPendingMessage: Sendable {
    // The message's id once it arrives, by which its copy is found.
    let id: String
    let text: String
    let attachments: [MessageAttachment]
}
