import Foundation
import StreamChatAI
import StreamCore
import Testing
import UIKit

@testable import StreamAgents

/// Frames exactly as `frameOf` in the router writes them.
private func event(_ json: String) throws -> AgentEvent {
    try JSONDecoder().decode(AgentEvent.self, from: Data(json.utf8))
}

/// How StreamChatAI's conversation shows a session: the channel's messages or an incognito
/// session's turns, what the agent is doing, the questions its tools ask, and what the person sends.
@MainActor
@Suite struct AgentTransportTests {
    /// A round of thinking as the router keeps it in Chat: only its opening.
    private static let thought = Data(
        #"{"type":"ai_reasoning","v":1,"id":"r1","status":"completed","preview":"Look up the order first.","duration_ms":1200}"#
            .utf8)

    /// The refund call as the router keeps its step in Chat, `status` as given.
    private static func refund(_ status: String, orderID: String = "A-1042") -> Data {
        Data(
            #"{"type":"ai_tool_call","v":1,"id":"c1","status":"\#(status)","name":"issue_refund","executor":"client","target_user_id":"jlahey","arguments":{"order_id":"\#(orderID)"},"approval":{"title":"Refund order A-1042?"}}"#
                .utf8)
    }

    /// The agent's reply in the channel, written for request `m1` and turn `t1`.
    private static func reply(
        id: String = "m2", writtenBy: String = "agent-7", status: String = "awaiting_approval", orderID: String = "A-1042",
        reasoning: LiveReasoning = LiveReasoning(), customData: [String: RawJSON]? = nil
    ) -> AgentMessage {
        AgentMessage(
            id: id, text: "I can refund it.",
            extraData: [
                "ai_generated": .bool(true), "generating": .bool(true),
                "support_runtime": .dictionary([
                    "role": .string("assistant"), "command_id": .string("m1"), "turn_id": .string("t1"),
                ]),
            ],
            writtenBy: writtenBy,
            steps: [("ai_reasoning", thought), ("ai_tool_call", refund(status, orderID: orderID))],
            reasoning: reasoning, customData: customData)
    }

    @Test func aRepliesStepsShowInOrderAndThePersonsMessageIsTheirs() {
        let question = AgentMessage(
            id: "m1", text: "Can I return order A-1042?", extraData: [:], writtenBy: "jlahey", steps: [])
        let reply = Self.reply()

        #expect(question.role == .user)
        #expect(!question.isGenerating)
        #expect(question.parts.isEmpty)
        #expect(reply.role == .assistant)
        #expect(reply.isGenerating)
        #expect(reply.parts.map(\.reasoning?.id) == ["r1", nil])
        #expect(reply.parts.map(\.toolCall?.id) == [nil, "c1"])
        #expect(reply.parts[1].toolCall?.status == .awaitingApproval)
    }

    /// A stored step keeps only the opening of its thinking, and the kit shows that when the
    /// message gives no more. The whole of it comes from the live updates, or for an incognito
    /// reply from its turns.
    @Test func aRoundOfThinkingShowsWholeFromTheLiveUpdatesOrTheTurns() throws {
        var live = LiveReasoning()
        live.add("Look up the order first. It arrived unopened, so the policy allows a refund.", at: 0, to: "r1", of: "m2")
        let step = try #require(Self.reply().parts.first?.reasoning)

        #expect(Self.reply(reasoning: live).reasoningText(for: step) == "Look up the order first. It arrived unopened, so the policy allows a refund.")
        #expect(Self.reply().reasoningText(for: step) == nil)
        #expect(Self.reply(id: "m3", reasoning: live).reasoningText(for: step) == nil, "another reply's r1")

        var conversation = Conversation()
        conversation.said("Is the Belem Tower open on Sunday?")
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1","prompt":"Is the Belem Tower open on Sunday?"}"#))
        conversation.apply(try event(#"{"type":"reasoning_delta","turn_id":"t1","text":"Look up its hours."}"#))
        let unkept = try #require(
            TurnMessage.messages(of: conversation, userID: "jlahey", isConnected: true).map(AgentMessage.init).last)
        let round = try #require(unkept.parts.first?.reasoning)
        #expect(unkept.reasoningText(for: round) == "Look up its hours.")
    }

    /// While Chat is still writing a reply, the UI its turn streamed on the socket shows.
    @Test func aReplyShowsTheUIItIsGivenOverItsOwn() {
        let streamed: [String: RawJSON] = [
            "ai_ui": .dictionary([
                "v": .number(1), "format": .string("openui"), "status": .string("streaming"),
                "content": .string("root = Card([hdr])"),
            ])
        ]

        #expect(Self.reply().uiDocument == nil)
        let shown = Self.reply(customData: streamed)
        #expect(shown.uiDocument?.text == "root = Card([hdr])")
        // Its custom data stays what Stream Chat keeps, for the app's own views to read.
        #expect(shown.customData["support_runtime"]?.dictionaryValue?["turn_id"] == .string("t1"))
        #expect(shown.customData["ai_ui"] == nil)
    }

    @Test func aCallIsAnsweredAsTheAgentsOwnReplyShowsIt() throws {
        // Newer than the agent's reply, and posted by somebody else under the same call's id.
        let forged = Self.reply(id: "m3", writtenBy: "mallory", orderID: "B-9")

        let shown = try #require(AgentTransport.shown("c1", in: [Self.reply(), forged], agentID: "agent-7"))

        #expect(shown.id == "c1")
        #expect(shown.name == "issue_refund")
        #expect(shown.writtenBy == "agent-7")
        #expect(shown.targetUserID == "jlahey")
        #expect(shown.requestID == "m1")
        #expect(shown.turnID == "t1")
        let arguments = try JSONDecoder().decode([String: RawJSON].self, from: Data(try #require(shown.arguments).utf8))
        #expect(arguments == ["order_id": .string("A-1042")])
    }

    @Test func aCallNoReplyOfTheAgentsShowsWaitingIsNotTakenFromTheConversation() {
        #expect(AgentTransport.shown("c1", in: [Self.reply(writtenBy: "mallory")], agentID: "agent-7") == nil)
        #expect(AgentTransport.shown("c1", in: [Self.reply(status: "completed")], agentID: "agent-7") == nil)
        #expect(AgentTransport.shown("c2", in: [Self.reply()], agentID: "agent-7") == nil)
        // A session that names no agent knows no reply to be the agent's.
        #expect(AgentTransport.shown("c1", in: [Self.reply(writtenBy: "")], agentID: "") == nil)
    }

    @Test func theAgentThinksOrRunsSkillsUntilItsReplyShows() {
        #expect(AgentTransport.activity(.responding) == AIAgentActivity(state: .thinking))
        #expect(
            AgentTransport.activity(.working(["trip_planning", "weather"]))
                == AIAgentActivity(state: .checkingExternalSources, text: "Working on trip planning and weather"))
        for state in [Conversation.State.idle, .listening, .ended] {
            #expect(AgentTransport.activity(state) == nil, "\(state)")
        }
    }

    /// Only the model failing leaves a reply unwritten: a call's hearing or voice failing ends no
    /// reply, and neither does the router refusing a frame it could not read.
    @Test func onlyTheModelFailingLeavesTheReplyUnanswered() throws {
        let failed: [(String, Bool)] = [
            (#"{"code":"provider_error","context":"llm","error":"upstream returned 500","type":"error"}"#, true),
            (#"{"code":"prompt_injection","context":"llm","error":"policy: the input reads as a prompt injection","type":"error"}"#, true),
            (#"{"code":"provider_error","context":"sts","error":"realtime session closed","type":"error"}"#, true),
            (#"{"code":"provider_error","context":"tts","error":"voice unavailable","type":"error"}"#, false),
            (#"{"code":"provider_error","context":"stt","error":"transcriber closed","type":"error"}"#, false),
            (#"{"error":"unreadable frame","type":"error"}"#, false),
        ]
        for (frame, unanswered) in failed {
            #expect(AgentTransport.couldNotAnswer(try event(frame)) == unanswered, "\(frame)")
        }
    }

    /// An incognito session keeps no channel: the conversation shows its turns as the socket
    /// carries them, says what the agent is doing, and a tool that asks first is answered over the
    /// socket, which then runs it.
    @Test func anIncognitoConversationShowsTheSessionsTurnsAndAnswersItsTools() async throws {
        let server = try ScriptedServer()
        defer { server.listener.cancel() }
        let refund = AgentTool(
            name: "issue_refund", description: "Refund an order", approval: .init(title: "Refund order A-1042?")
        ) { arguments in
            "Refunded \(arguments["order_id"]?.stringValue ?? "")"
        }
        let url = try #require(try await server.addresses.first(where: { @Sendable _ in true }))
        let session = AgentSession(
            backend: Backend(url: url, customerID: "test"),
            session: Session(
                .init(
                    agentId: "agent-7", callId: "", callType: "agent", createdAt: Date(), id: "s1",
                    modality: .text, state: .live, text: true, userId: "jlahey")),
            tools: [refund])
        await session.start()
        defer { Task { await session.close() } }
        let conversation = try await AIConversation(session: session)

        try await server.send(#"{"type":"responding","turn_id":"t1","prompt":"Can I return order A-1042?"}"#)
        #expect(await until { conversation.activity?.state == .thinking })

        try await server.send(#"{"type":"response_delta","turn_id":"t1","text":"Let me refund it."}"#)
        try await server.send(
            #"{"type":"tool_call.started","tool_call_id":"c1","tool":"issue_refund","turn_id":"t1","status":"in_progress","started_at":"2026-12-04T10:00:03Z","duration_ms":0}"#
        )
        try await server.send(
            #"{"type":"tool_call","id":"c1","name":"issue_refund","arguments":"{\"order_id\":\"A-1042\"}","request_id":"m1","turn_id":"t1"}"#
        )
        #expect(await until { conversation.messages.last?.parts.first?.toolCall?.status == .awaitingApproval })
        let reply = try #require(conversation.messages.last)
        #expect(reply.role == .assistant)
        #expect(reply.text == "Let me refund it.")
        #expect(reply.isGenerating)

        let approver = try #require(conversation.approver)
        #expect(approver.userID == "jlahey")
        try await approver.decide(try #require(reply.parts.first?.toolCall), true)

        var commands = server.commands.makeAsyncIterator()
        let answer = try JSONDecoder().decode([String: RawJSON].self, from: try #require(try await commands.next()))
        #expect(answer["type"] == .string("tool_approval"))
        #expect(answer["tool_call_id"] == .string("c1"))
        #expect(answer["allowed"] == .bool(true))
        let result = try JSONDecoder().decode([String: RawJSON].self, from: try #require(try await commands.next()))
        #expect(result["type"] == .string("tool_result"))
        #expect(result["output"] == .string("Refunded A-1042"))
    }

    /// The model failing leaves nothing in a channel to say so, so the conversation hears it from
    /// the session, and offers to ask again.
    @Test func aReplyTheModelCouldNotWriteShowsAsTheAgentNotAnswering() async throws {
        let server = try ScriptedServer()
        defer { server.listener.cancel() }
        let url = try #require(try await server.addresses.first(where: { @Sendable _ in true }))
        let session = AgentSession(
            backend: Backend(url: url, customerID: "test"),
            session: Session(
                .init(
                    agentId: "agent-7", callId: "", callType: "agent", createdAt: Date(), id: "s1",
                    modality: .text, state: .live, text: true, userId: "jlahey")),
            tools: [])
        await session.start()
        defer { Task { await session.close() } }
        let conversation = try await AIConversation(session: session)

        try await server.send(#"{"type":"responding","turn_id":"t1","prompt":"Where is order A-1042?"}"#)
        try await server.send(#"{"code":"provider_error","context":"llm","error":"upstream returned 500","type":"error"}"#)

        #expect(await until { conversation.error is AIAgentError })
        #expect(conversation.activity?.state == .error)
    }

    /// A phone has nowhere public to put a photo, so each goes with the question inline, shrunk
    /// to what a model needs. A file that isn't a photo is refused before anything is asked.
    @Test func aPhotoGoesWithTheQuestionShrunkAndAnyOtherFileIsRefused() async throws {
        let server = try SessionServer { method, path, _ in
            guard method == "POST", path.hasSuffix("/responses") else { return nil }
            return SessionServer.Answer(
                status: 201, headers: ["Content-Type": "application/json"],
                body: #"{"id":"r1","session_id":"s1","status":"running","created_at":"2026-12-04T10:00:00Z"}"#)
        }
        defer { server.listener.cancel() }
        let session = AgentSession(
            backend: Backend(url: try await server.url(), customerID: "test"),
            session: Session(
                .init(
                    agentId: "agent-7", callId: "", callType: "agent", createdAt: Date(), id: "s1",
                    modality: .text, state: .live, text: true, userId: "jlahey")),
            tools: [], watched: false)
        let transport = try await AgentTransport(session)
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        let notes = folder.appendingPathComponent("receipt.txt")
        try Data("Order A-1042, 49.90 EUR".utf8).write(to: notes)
        let photo = folder.appendingPathComponent("parcel.png")
        let format = UIGraphicsImageRendererFormat.default()
        format.scale = 1
        let parcel = UIGraphicsImageRenderer(size: CGSize(width: 3000, height: 2000), format: format).image { context in
            UIColor.brown.setFill()
            context.fill(CGRect(x: 0, y: 0, width: 3000, height: 2000))
        }
        try #require(parcel.pngData()).write(to: photo)

        await #expect(throws: AgentsError.self) {
            try await transport.send(AIConversationRequest(kind: .message, text: "Here is the receipt", attachments: [notes]))
        }
        try await transport.send(AIConversationRequest(kind: .message, text: "It arrived like this", attachments: [photo]))

        let request = try await server.request()
        #expect(request.path == "/v1/agents/sessions/s1/responses")
        #expect(request.body["text"] == .string("It arrived like this"), "the refused question was never sent")
        let images = try #require(request.body["images"]?.arrayValue)
        #expect(images.count == 1)
        let url = try #require(images.first?.dictionaryValue?["url"]?.stringValue)
        let prefix = "data:image/jpeg;base64,"
        #expect(url.hasPrefix(prefix))
        let jpeg = try #require(Data(base64Encoded: String(url.dropFirst(prefix.count))))
        let sent = try #require(UIImage(data: jpeg))
        #expect(sent.size == CGSize(width: 1280, height: 853))
    }
}
