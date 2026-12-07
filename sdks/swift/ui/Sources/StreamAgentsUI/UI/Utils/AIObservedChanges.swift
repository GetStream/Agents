//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Combine

// Lets a view follow an object it reads from without naming the object's type, such as the
// AgentSessionState an AIConversationView shows.
@available(iOS 15.0, macOS 12.0, *)
final class AIObservedChanges: ObservableObject {
    let objectWillChange: ObservableObjectPublisher

    init(_ objectWillChange: ObservableObjectPublisher) {
        self.objectWillChange = objectWillChange
    }
}
