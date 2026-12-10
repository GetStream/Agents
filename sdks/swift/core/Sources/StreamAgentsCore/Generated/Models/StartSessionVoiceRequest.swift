import Foundation
import StreamCore

final class StartSessionVoiceRequest: Sendable, Encodable {
    /// An existing Stream call for the agent to join, by its type and id.
    let call: SessionCall?
    /// Maximum duration of this voice call in seconds before the router ends it automatically. Omitted keeps the session or agent config limit (default 1800 / 30 minutes); 0 means unlimited. Server-side only: a device sending it is refused with a 403.
    let maxDurationSeconds: Int?

    init(call: SessionCall? = nil, maxDurationSeconds: Int? = nil) {
        self.call = call
        self.maxDurationSeconds = maxDurationSeconds
    }

    func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: StringCodingKey.self)
        try container.encodeIfPresent(call, forKey: .call)
        try container.encodeIfPresent(maxDurationSeconds, forKey: .maxDurationSeconds)
    }

}
