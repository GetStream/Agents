import Foundation
import ImageIO
import StreamCore
import Testing
import UIKit
import UniformTypeIdentifiers

@testable import StreamAgentsCore

/// Frames exactly as `frameOf` in the router writes them.
private func event(_ json: String) throws -> AgentEvent {
    try JSONDecoder().decode(AgentEvent.self, from: Data(json.utf8))
}

/// How a session's conversation is read: the channel's messages or an incognito session's turns,
/// the questions its tools ask, and the photos the person sends.
@MainActor
@Suite struct MessageFeedTests {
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
        #expect(reply.parts[1].toolCall?.status == "awaiting_approval")
    }

    /// A stored step keeps only the opening of its thinking, which shows when the message gives
    /// no more. The whole of it comes from the live updates, or for an incognito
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

        #expect(Self.reply().ui == nil)
        let shown = Self.reply(customData: streamed)
        #expect(shown.ui == MessagePart.UI(format: "openui", content: "root = Card([hdr])", isStreaming: true))
        // Its custom data stays what Stream Chat keeps, for the app's own views to read.
        #expect(shown.customData["support_runtime"]?.dictionaryValue?["turn_id"] == .string("t1"))
        #expect(shown.customData["ai_ui"] == nil)
    }

    @Test func aCallIsAnsweredAsTheAgentsOwnReplyShowsIt() throws {
        // Newer than the agent's reply, and posted by somebody else under the same call's id.
        let forged = Self.reply(id: "m3", writtenBy: "mallory", orderID: "B-9")

        let shown = try #require(MessageFeed.shown("c1", in: [Self.reply(), forged], agentID: "agent-7"))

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
        #expect(MessageFeed.shown("c1", in: [Self.reply(writtenBy: "mallory")], agentID: "agent-7") == nil)
        #expect(MessageFeed.shown("c1", in: [Self.reply(status: "completed")], agentID: "agent-7") == nil)
        #expect(MessageFeed.shown("c2", in: [Self.reply()], agentID: "agent-7") == nil)
        // A session that names no agent knows no reply to be the agent's.
        #expect(MessageFeed.shown("c1", in: [Self.reply(writtenBy: "")], agentID: "") == nil)
    }

    /// A sign-in opens only the page the agent's own reply shows the person, whatever page a newer
    /// step somebody else posted under the same call's id names, and is declined only then.
    @Test func aSignInIsThePageTheAgentsReplyShowsThePerson() {
        func asking(_ writtenBy: String, target: String = "jlahey", url: String) -> AgentMessage {
            AgentMessage(
                id: "m-\(writtenBy)-\(target)", text: "", extraData: ["ai_generated": .bool(true)], writtenBy: writtenBy,
                steps: [
                    (
                        "ai_tool_call",
                        Data(
                            #"{"type":"ai_tool_call","v":1,"id":"c1","status":"awaiting_authorization","name":"linear_create_issue","target_user_id":"\#(target)","authorization":{"title":"Connect Linear","url":"\#(url)","handoff_token":"h1"}}"#
                                .utf8)
                    )
                ])
        }
        let agents = asking("agent-7", url: "https://router.example/connect/linear")
        let forged = asking("mallory", url: "https://attacker.example/connect")

        #expect(
            MessageFeed.signIn("c1", in: [agents, forged], agentID: "agent-7", userID: "jlahey")?.absoluteString
                == "https://router.example/connect/linear#handoff_token=h1")
        #expect(MessageFeed.signIn("c1", in: [forged], agentID: "agent-7", userID: "jlahey") == nil)
        #expect(
            MessageFeed.signIn("c1", in: [asking("agent-7", target: "roy", url: "https://router.example/connect/linear")], agentID: "agent-7", userID: "jlahey")
                == nil, "the call waits for somebody else")
        #expect(MessageFeed.signIn("c2", in: [agents], agentID: "agent-7", userID: "jlahey") == nil)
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
            #expect(MessageFeed.couldNotAnswer(try event(frame)) == unanswered, "\(frame)")
        }
    }

    /// An incognito session keeps no channel: the state shows its turns as the socket carries
    /// them, and a tool that asks first is answered over the socket, which then runs it.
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
        let state = AgentSessionState.fromSession(session)
        defer {
            Task {
                await state.close()
                await session.close()
            }
        }
        #expect(await until { state.connection == .ready })

        try await server.send(#"{"type":"responding","turn_id":"t1","prompt":"Can I return order A-1042?"}"#)
        #expect(await until { state.status.isBusy })

        try await server.send(#"{"type":"response_delta","turn_id":"t1","text":"Let me refund it."}"#)
        try await server.send(
            #"{"type":"tool_call.started","tool_call_id":"c1","tool":"issue_refund","turn_id":"t1","status":"in_progress","started_at":"2026-12-04T10:00:03Z","duration_ms":0}"#
        )
        try await server.send(
            #"{"type":"tool_call","id":"c1","name":"issue_refund","arguments":"{\"order_id\":\"A-1042\"}","request_id":"m1","turn_id":"t1"}"#
        )
        #expect(await until { state.messages.last?.approval != nil })
        let reply = try #require(state.messages.last)
        #expect(reply.role == .assistant)
        #expect(reply.text == "Let me refund it.")
        #expect(reply.isGenerating)
        #expect(reply.approval?.title == "Refund order A-1042?")

        state.decideTool("c1", allowed: true)

        var commands = server.commands.makeAsyncIterator()
        let answer = try JSONDecoder().decode([String: RawJSON].self, from: try #require(try await commands.next()))
        #expect(answer["type"] == .string("tool_approval"))
        #expect(answer["tool_call_id"] == .string("c1"))
        #expect(answer["allowed"] == .bool(true))
        let result = try JSONDecoder().decode([String: RawJSON].self, from: try #require(try await commands.next()))
        #expect(result["type"] == .string("tool_result"))
        #expect(result["output"] == .string("Refunded A-1042"))
    }

    /// The model failing leaves nothing in a channel to say so, so the state hears it from the
    /// session, and says the agent couldn't answer.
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
        let state = AgentSessionState.fromSession(session)
        defer {
            Task {
                await state.close()
                await session.close()
            }
        }
        #expect(await until { state.connection == .ready })

        try await server.send(#"{"type":"responding","turn_id":"t1","prompt":"Where is order A-1042?"}"#)
        try await server.send(#"{"code":"provider_error","context":"llm","error":"upstream returned 500","type":"error"}"#)

        #expect(await until { state.status == .error(message: "The agent couldn't answer.", canRetry: false) })
    }

    /// A phone has nowhere public to put a photo, so each goes with the question inline, shrunk
    /// to what a model needs. A file that isn't a photo is refused.
    @Test func aPhotoGoesWithTheQuestionShrunkAndAnyOtherFileIsRefused() async throws {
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

        await #expect(throws: AgentsError.self) { try await MessageFeed.images([photo, notes]) }
        let images = try await MessageFeed.images([photo])

        #expect(images.count == 1)
        let url = try #require(images.first?.url)
        let prefix = "data:image/jpeg;base64,"
        #expect(url.hasPrefix(prefix))
        let jpeg = try #require(Data(base64Encoded: String(url.dropFirst(prefix.count))))
        let sent = try #require(UIImage(data: jpeg))
        #expect(sent.size == CGSize(width: 1280, height: 853))
    }

    @Test func audioAndImageAttachmentsEncodeTogetherAndRejectMultipleAudioFiles() async throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }

        let photo = folder.appendingPathComponent("pic.png")
        let format = UIGraphicsImageRendererFormat.default()
        format.scale = 1
        let image = UIGraphicsImageRenderer(size: CGSize(width: 100, height: 100), format: format).image { context in
            UIColor.blue.setFill()
            context.fill(CGRect(x: 0, y: 0, width: 100, height: 100))
        }
        try #require(image.pngData()).write(to: photo)

        let audio1 = folder.appendingPathComponent("note.m4a")
        let audioBytes = Data("fake-m4a-payload".utf8)
        try audioBytes.write(to: audio1)

        let audio2 = folder.appendingPathComponent("second.wav")
        try Data("fake-wav".utf8).write(to: audio2)

        let video = folder.appendingPathComponent("clip.mp4")
        try Data("fake-mp4-video".utf8).write(to: video)

        #expect(MessageFeed.isAudioFile(audio1))
        #expect(!MessageFeed.isAudioFile(video))

        let encoded = try await MessageFeed.attachments(of: .init(text: "", attachments: [photo, audio1]))
        #expect(encoded.images.count == 1)
        let audio = try #require(encoded.audio)
        #expect(audio.url == "data:audio/mp4;base64," + audioBytes.base64EncodedString())

        await #expect(throws: AgentsError.self) {
            _ = try await MessageFeed.attachments(of: .init(text: "", attachments: [audio1, audio2]))
        }
        await #expect(throws: AgentsError.self) {
            _ = try await MessageFeed.attachments(of: .init(text: "", attachments: [video]))
        }
    }

    /// Three photos as a phone's camera takes them are more than the router takes in one
    /// question: it answers 413 to one over 1 MiB, or over 12 MiB with a voice note, which counts
    /// too. Each photo is shrunk until the whole request fits, and still reads at 1280 pixels on
    /// its longest side, the right way up, without where it was taken.
    @Test(arguments: [0, 8 << 20])
    func threeFullSizePhotosFitTheRoutersLimit(voiceNoteBytes: Int) async throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        var attachments = try [CGImagePropertyOrientation.right, .up, .up].enumerated().map { index, orientation in
            let photo = folder.appendingPathComponent("IMG_000\(index + 1).JPG")
            try Self.cameraPhoto(seed: UInt64(index + 1), orientation: orientation).write(to: photo)
            return photo
        }
        if voiceNoteBytes > 0 {
            let note = folder.appendingPathComponent("note.m4a")
            try Data(count: voiceNoteBytes).write(to: note)
            attachments.append(note)
        }
        // Made after the photos: its streams end 30 s after it starts.
        let server = try RouterServer(upgrades: [.frames([], then: .open)])
        defer { server.listener.cancel() }
        let session = AgentSession(
            backend: Backend(url: try await server.url(), customerID: "test"),
            session: Session(
                .init(
                    agentId: "agent-7", callId: "", callType: "agent", createdAt: Date(), id: "s1",
                    modality: .text, state: .live, text: true, userId: "jlahey")),
            tools: [])
        let state = AgentSessionState.fromSession(session)
        defer {
            Task {
                await state.close()
                await session.close()
            }
        }

        state.createResponse("What's in these photos?", attachments: attachments)

        var requests = server.requests.makeAsyncIterator()
        var asked: RouterServer.Request?
        while asked == nil, let request = try await requests.next() {
            if request.path == "/v1/agents/sessions/s1/responses" { asked = request }
        }
        let question = try #require(asked)
        let length = try #require(Int(question.headers["content-length"] ?? ""))
        let limit = voiceNoteBytes > 0 ? 12 << 20 : 1 << 20
        #expect(length <= limit)
        #expect((question.body["audio"] != nil) == (voiceNoteBytes > 0))
        let prefix = "data:image/jpeg;base64,"
        let images = try #require(question.body["images"]?.arrayValue).map { $0["url"]?.stringValue ?? "" }
        #expect(images.count == 3)
        var sizes: [CGSize] = []
        for url in images {
            #expect(url.hasPrefix(prefix))
            let jpeg = try #require(Data(base64Encoded: String(url.dropFirst(prefix.count))))
            let source = try #require(CGImageSourceCreateWithData(jpeg as CFData, nil))
            let properties = try #require(CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any])
            #expect(properties[kCGImagePropertyGPSDictionary] == nil, "where it was taken stays on the phone")
            #expect((properties[kCGImagePropertyOrientation] as? Int ?? 1) == 1, "turned in its pixels")
            sizes.append(
                CGSize(
                    width: properties[kCGImagePropertyPixelWidth] as? Int ?? 0,
                    height: properties[kCGImagePropertyPixelHeight] as? Int ?? 0))
        }
        #expect(sizes == [CGSize(width: 960, height: 1280), CGSize(width: 1280, height: 960), CGSize(width: 1280, height: 960)])
    }

    /// A photo as a phone's camera takes one: 4032 by 3024, a JPEG of several megabytes with
    /// detail everywhere, so it shrinks no better than a real one, taken in Amsterdam and turned
    /// by `orientation`. Its noise is drawn at a third of the size and scaled up, so it outlasts
    /// the shrink, and is the same for the same `seed`.
    private static func cameraPhoto(seed: UInt64, orientation: CGImagePropertyOrientation) throws -> Data {
        let (width, height) = (1344, 1008)
        var pixels = [UInt8](repeating: 255, count: width * height * 4)
        var state = seed
        pixels.withUnsafeMutableBufferPointer { pixels in
            for y in 0..<height {
                for x in 0..<width {
                    // SplitMix64.
                    state &+= 0x9E37_79B9_7F4A_7C15
                    var bits = state
                    bits = (bits ^ (bits >> 30)) &* 0xBF58_476D_1CE4_E5B9
                    bits = (bits ^ (bits >> 27)) &* 0x94D0_49BB_1331_11EB
                    bits ^= bits >> 31
                    let index = (y * width + x) * 4
                    pixels[index] = UInt8(clamping: x * 255 / width + Int(bits & 0x3F) - 32)
                    pixels[index + 1] = UInt8(clamping: y * 255 / height + Int(bits >> 16 & 0x3F) - 32)
                    pixels[index + 2] = UInt8(clamping: 128 + Int(bits >> 32 & 0x3F) - 32)
                }
            }
        }
        let space = CGColorSpaceCreateDeviceRGB()
        let info = CGImageAlphaInfo.noneSkipLast.rawValue
        let noise = try #require(
            pixels.withUnsafeMutableBytes { bytes in
                CGContext(
                    data: bytes.baseAddress, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
                    space: space, bitmapInfo: info)?.makeImage()
            })
        let camera = try #require(
            CGContext(
                data: nil, width: width * 3, height: height * 3, bitsPerComponent: 8, bytesPerRow: 0, space: space,
                bitmapInfo: info))
        camera.interpolationQuality = .none
        camera.draw(noise, in: CGRect(x: 0, y: 0, width: width * 3, height: height * 3))
        let data = NSMutableData()
        let destination = try #require(CGImageDestinationCreateWithData(data, UTType.jpeg.identifier as CFString, 1, nil))
        CGImageDestinationAddImage(
            destination, try #require(camera.makeImage()),
            [
                kCGImageDestinationLossyCompressionQuality: 0.9,
                kCGImagePropertyOrientation: orientation.rawValue,
                kCGImagePropertyGPSDictionary: [
                    kCGImagePropertyGPSLatitude: 52.3676, kCGImagePropertyGPSLatitudeRef: "N",
                    kCGImagePropertyGPSLongitude: 4.9041, kCGImagePropertyGPSLongitudeRef: "E",
                ],
            ] as CFDictionary)
        try #require(CGImageDestinationFinalize(destination))
        return data as Data
    }
}
