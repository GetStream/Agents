import Foundation

/// What a fork carried of its parent's conversation, for a screen to show above the fork's own:
/// a fork's channel starts empty, since the history went to its model alone.
///
/// One level: the parent's channel holds only its own turns, not the ones it was forked with,
/// which is also all the router hands a fork. Never more than the fork carried: a fork point
/// that cannot be found shows nothing.
enum ForkHistory {
    /// The messages of `fork`'s parent up to where the fork's history stops, oldest first, or none
    /// for a session that is not a fork, one forked without history and one whose parent kept no
    /// channel. `channel` reads every message of the channel it names, oldest first.
    @MainActor
    static func read(
        _ fork: Session, backend: Backend, channel: (String) async throws -> [AgentMessage]
    ) async throws -> [AgentMessage] {
        guard !fork.forkedFrom.isEmpty, let point = fork.forkPoint, point.carriedHistory else { return [] }
        let parentID = fork.forkedFrom
        let parent = Session(try await backend.call { @Sendable in try await $0.getSession(id: parentID) })
        guard !parent.conversationID.isEmpty else { return [] }
        let shown = try await channel(parent.conversationID)
        guard let responseID = point.responseID else {
            return written(by: fork.createdAt, in: shown)
        }
        if let kept = upTo(responseID, in: shown) {
            return kept
        }
        guard let branch = try await hidden(responseID, of: parent.id, backend: backend) else {
            // The conversation shows the response with no reply, as one stopped before it wrote
            // any: its question ends what the fork carried. A turn spoken on a call has neither.
            return shown.lastIndex { $0.responseID == responseID }.map { Array(shown[...$0]) } ?? []
        }
        return upTo(responseID, in: shown, branch: branch)
    }

    /// The channel up to the reply of response `responseID`, or nil when no reply of it shows
    /// there: the parent regenerated or edited it after the fork, which hid it, or it is a turn
    /// spoken on a call, whose messages carry no response.
    static func upTo(_ responseID: String, in channel: [AgentMessage]) -> [AgentMessage]? {
        guard let reply = channel.lastIndex(where: { $0.responseID == responseID && $0.role == .assistant })
        else { return nil }
        return Array(channel[...reply])
    }

    /// The channel before where `branch`, the hidden branch holding response `responseID`, left
    /// it, then the branch up to that response's last message. None when the branch holds no
    /// message of it.
    static func upTo(_ responseID: String, in channel: [AgentMessage], branch: [AgentMessage]) -> [AgentMessage] {
        // The branch is in the order of its turns; a message an earlier switch sent again is
        // newer than where it left, so the oldest one is where it did.
        guard let last = branch.lastIndex(where: { $0.responseID == responseID }),
            let left = branch.compactMap(\.createdAt).min()
        else { return [] }
        return channel.filter { $0.createdAt.map { $0 < left } ?? false } + branch[...last]
    }

    /// The channel's messages written by `date`: what a fork carried of a parent that had recorded
    /// no response, made at `date`.
    static func written(by date: Date, in channel: [AgentMessage]) -> [AgentMessage] {
        channel.filter { $0.createdAt.map { $0 <= date } ?? false }
    }

    /// The messages of the branch holding response `responseID` of session `sessionID`, from
    /// where it left the conversation, or nil when the conversation shows the response.
    private static func hidden(_ responseID: String, of sessionID: String, backend: Backend) async throws
        -> [AgentMessage]?
    {
        var messages: [AgentMessage] = []
        var cursor: String?
        repeat {
            let after = cursor
            let page = try await backend.call { @Sendable in
                try await $0.getResponseBranch(id: sessionID, responseId: responseID, cursor: after, limit: 200)
            }
            if page.active { return nil }
            messages += page.items.map(AgentMessage.init)
            cursor = page.hasMore ? page.nextCursor : nil
        } while cursor != nil
        return messages
    }
}
