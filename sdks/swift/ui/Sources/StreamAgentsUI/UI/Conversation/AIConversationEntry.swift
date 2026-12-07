//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

/// A row of an ``AIConversationView`` of an `AgentSessionState`: a message, or one the person
/// sent that is on its way.
@available(iOS 15.0, macOS 12.0, *)
public final class AIConversationEntry: Identifiable {
    /// The message's id, or, for the copy of a message that was on its way, that message's.
    public let id: AnyHashable
    // The message, or nil for a message the person sent that is on its way.
    let message: AIMessage?
    // The message the person sent that is on its way, until its copy arrives.
    let pending: AIPendingMessage?
    // What the person sent with a message on its way, which its copy shows rather than load
    // it again.
    let sentAttachments: [MessageAttachment]
    // Whether it is a reply that ends the conversation, which can be asked for again.
    var isLatestReply = false

    init(id: AnyHashable, message: AIMessage, sentAttachments: [MessageAttachment]) {
        self.id = id
        self.message = message
        pending = nil
        self.sentAttachments = sentAttachments
    }

    init(pending: AIPendingMessage) {
        id = AnyHashable(pending.id)
        message = nil
        self.pending = pending
        sentAttachments = []
    }

    var isFromUser: Bool {
        message.map { $0.role == .user } ?? true
    }
}

// Matches the messages the person sent while they were on their way to the copies that
// arrive, so each copy takes over its row.
@available(iOS 15.0, macOS 12.0, *)
@MainActor
final class AIPendingMessageTracker {
    // The person's messages each pending message's copy cannot be: those there were when it
    // was first seen, and those that arrived since without being its copy, such as older ones.
    private var seen: [String: Set<AnyHashable>] = [:]
    // The pending message each copy took over, by the copy's id.
    private var copies: [AnyHashable: AIPendingMessage] = [:]
    // The pending message of the last update, whose copy can arrive in the update that stops
    // passing it.
    private var lastPending: AIPendingMessage?
    // The person's messages in the last update, nil before the first.
    private var lastSent: Set<AnyHashable>?

    // The id the question on its way shows under, a new one for each question, which the state
    // shows under one id.
    private var pendingID: (text: String, id: String)?

    nonisolated init() { /* Nothing to set up. */ }

    // A conversation's messages apart from the person's question on its way, and that question.
    func split(_ messages: [AIMessage]) -> (messages: [AIMessage], pending: AIPendingMessage?) {
        guard let last = messages.last, last.isPending else {
            pendingID = nil
            return (messages, nil)
        }
        let id = pendingID.flatMap { $0.text == last.text ? $0.id : nil } ?? UUID().uuidString
        pendingID = (last.text, id)
        return (messages.dropLast(), AIPendingMessage(id: id, text: last.text, attachments: last.attachments))
    }

    // The rows of a conversation: its messages, apart from replies with nothing to show yet,
    // and a message on its way until its copy arrives. A reply's UI shows when `canShow` reads it.
    func entries(
        for messages: [AIMessage],
        pending: AIPendingMessage?,
        canShow: ((MessagePart.UI) -> Bool)? = nil
    ) -> [AIConversationEntry] {
        var showsPending = pending != nil
        let sent = messages.filter { $0.role == .user }
        let ids = Set(sent.map { AnyHashable($0.id) })
        // A copy that arrives in the update that stops passing its pending message still
        // takes over its row. Only then: a message sent later is not the copy of one that failed.
        if let awaited = pending ?? lastPending {
            // First seen, the copy may already be here: only the messages that were there in
            // the last update are known. A message being edited is left out while it waits.
            let known = seen[awaited.id] ?? firstKnown(for: awaited, ids: ids)
            let earlier = copies.first { $0.value.id == awaited.id && ids.contains($0.key) }?.key
            // The message with its id is its copy, even after another message took its row.
            let exact = AnyHashable(awaited.id)
            let matched = ids.contains(exact) ? exact : earlier
            if let copy = matched ?? copy(of: awaited, in: sent, known: known) {
                // Only its copy keeps its row, also when another message that took it is gone
                // from this update and comes back later.
                copies = copies.filter { $0.key == copy || $0.value.id != awaited.id }
                // A message edited again is the copy of its latest edit once it says what that
                // edit does: an edit that failed brings it back as the edit before left it.
                let says = sent.contains { AnyHashable($0.id) == copy && $0.text == awaited.text }
                if copies[copy] == nil || says {
                    copies[copy] = awaited
                }
                showsPending = false
            } else {
                seen[awaited.id] = known.union(ids)
            }
        }
        lastPending = pending
        lastSent = ids
        var entries = messages.filter { Self.showsSomething($0, canShow: canShow) }.map { message in
            let taken = copies[AnyHashable(message.id)]
            return AIConversationEntry(
                id: taken.map { AnyHashable($0.id) } ?? AnyHashable(message.id),
                message: message,
                sentAttachments: taken?.attachments ?? []
            )
        }
        if showsPending, let pending {
            entries.append(AIConversationEntry(pending: pending))
        }
        if let last = entries.indices.last, !entries[last].isFromUser {
            entries[last].isLatestReply = true
        }
        return entries
    }

    // The person's messages a pending message's copy cannot be, the first time it is passed: those
    // of the last update, and the message on its way before it, such as one stopped before it
    // arrived, which can still arrive under its id.
    private func firstKnown(for pending: AIPendingMessage, ids: Set<AnyHashable>) -> Set<AnyHashable> {
        var known = lastSent.map { $0.intersection(ids) } ?? ids
        if let lastPending, lastPending.id != pending.id {
            known.insert(AnyHashable(lastPending.id))
        }
        return known
    }

    // The copy of a message that was on its way: the person's message with its id, when the app
    // knew it. Otherwise their first after those known, which older messages loading above
    // cannot be. With none of theirs known, such as when older messages arrive with it, it is
    // their latest, when that is the only new one or says the same.
    private func copy(
        of pending: AIPendingMessage,
        in sent: [AIMessage],
        known: Set<AnyHashable>
    ) -> AnyHashable? {
        let ids = sent.map { AnyHashable($0.id) }
        if let exact = ids.first(where: { $0 == AnyHashable(pending.id) }) {
            return exact
        }
        if let lastKnown = ids.lastIndex(where: known.contains) {
            return ids.dropFirst(lastKnown + 1).first
        }
        let new = sent.filter { !known.contains(AnyHashable($0.id)) }
        guard let latest = new.last, new.count == 1 || latest.text == pending.text else { return nil }
        return AnyHashable(latest.id)
    }

    // Whether a message shows anything: a reply needs content of its own, or UI that `canShow` reads.
    private static func showsSomething(_ message: AIMessage, canShow: ((MessagePart.UI) -> Bool)?) -> Bool {
        guard message.hasEmptyContent else { return true }
        guard let canShow, let document = message.ui else { return false }
        return canShow(document)
    }
}
