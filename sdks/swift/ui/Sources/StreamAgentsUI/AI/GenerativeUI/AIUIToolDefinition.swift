//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore

/// One of the app's tools as a reply's UI can run it, which a renderer lists in the agent's
/// instructions. ``AIUIHost`` makes one for each of its tools.
@available(iOS 15.0, macOS 12.0, *)
public struct AIUIToolDefinition: Hashable, Sendable {
    public var name: String
    public var description: String?
    /// A JSON Schema object describing the arguments, or nil for a tool that takes none.
    public var inputSchema: RawJSON?
    /// Whether it only reads, so the UI runs it whenever it asks, such as to load data while it
    /// shows, and not only when the person taps something that runs it.
    public var isReadOnly: Bool

    public init(name: String, description: String? = nil, inputSchema: RawJSON? = nil, isReadOnly: Bool = false) {
        self.name = name
        self.description = description
        self.inputSchema = inputSchema
        self.isReadOnly = isReadOnly
    }
}
