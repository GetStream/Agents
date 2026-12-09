import Combine
import Foundation
import StreamAgentsCore
import StreamVideo

private let kind = "video"

extension StreamAgents {
    /// Hands over the app's own Stream Video client, so every call is joined on it.
    ///
    /// An app with a `StreamVideo` of its own must hand it over: building another makes that
    /// one the process's current instance, which Stream's call views and CallKit read. It is
    /// never disconnected here.
    public func use(_ video: StreamVideo) {
        backend.give(kind, video)
    }

    /// Puts an agent on a new session's own call, `agent:<session id>`, and follows it, which is
    /// `VoiceSession.start`. `join()` puts this device on the same call.
    public func voice(agent: String? = nil, tools: [AgentTool] = []) async throws -> VoiceSession {
        try await VoiceSession.start(agents: self, agent: agent, tools: tools)
    }

    /// Puts an agent on a new session's own call, configured in full.
    public func voice(_ options: SessionOptions) async throws -> VoiceSession {
        try await VoiceSession.start(agents: self, options)
    }
}

/// A spoken conversation: the agent on a call, and this device on the same call.
///
/// Two things happen, in this order:
///
/// 1. The router starts a session with voice on, which puts the agent on the session's own
///    call, `agent:<session id>`.
/// 2. Stream's Video SDK joins that call as the user `setUser` named, and audio starts
///    flowing.
///
/// The transcript comes over the session socket rather than out of the call, so what is said
/// is readable even before anybody is listening to it. That is `session`, which is the same
/// `AgentSession` a text conversation uses, and can be the chat's own: `VoiceSession(_:)` joins
/// the call of a chat moved onto it with `startVoice()`. A change to `session` is a change to
/// this, so a view observing the voice session follows its conversation too.
@MainActor
public final class VoiceSession: ObservableObject {
    /// The conversation: the transcript, and what the agent is doing.
    public let session: AgentSession

    /// The Stream call this device is on, once it has joined.
    @Published public private(set) var call: Call? {
        didSet { joined.withLock { $0 = call } }
    }

    /// `call`, held where `deinit`, which is not on the main actor, can read it.
    private let joined = AllocatedUnfairLock<Call?>(nil)

    /// Whether this device's microphone is on.
    @Published public private(set) var isMuted = false

    /// Whether this device's camera is on.
    @Published public private(set) var isCameraEnabled = false

    /// Why joining, muting or the camera failed, or nil. Set rather than thrown because joining
    /// happens in a `task`, where there is nobody to throw to. Stream Video's own errors are
    /// `.transport`, with Stream's error inside.
    @Published public private(set) var failure: AgentsError?

    /// Passes the conversation's changes on as this one's.
    private var following: AnyCancellable?

    /// How `session` came, which says what leaving does to it.
    private let holding: Holding
    /// What the camera showed lately, while it is on, for the agent to look at.
    private let frames = CameraFrames()
    /// Whether the call is being joined, is joined or was left, which says what a join, a
    /// leave and a camera change arriving at each other's awaits may do.
    private var phase = CallPhase()

    /// How a voice session holds its `AgentSession`, which says what `leave()` does to it.
    enum Holding {
        /// `start` opened it: leaving closes it, ending the session.
        case owned
        /// `attach` opened a socket of its own on a session something else holds: leaving
        /// detaches it, and the session runs on.
        case watching
        /// Handed over by whoever holds it, such as a chat moved onto its call: leaving leaves
        /// the call only, and the session goes on being followed, since the chat goes on.
        case handed
    }

    /// Starts an agent on the new session's own call, `agent:<session id>`, follows it, and
    /// prepares to join it. It opens as `sessions.create` does: watched by the time it returns.
    public static func start(
        agents: StreamAgents,
        agent: String? = nil,
        tools: [AgentTool] = []
    ) async throws -> VoiceSession {
        try await start(agents: agents, SessionOptions(agent: agent, tools: tools))
    }

    /// Starts an agent on a new session's own call, configured in full: its title, where a
    /// sign-in goes back to, whether it is incognito, what it remembers. `startVoice` and
    /// `watch` are always on, since the call and its transcript are what this is for.
    public static func start(agents: StreamAgents, _ options: SessionOptions) async throws -> VoiceSession {
        var options = options
        options.startVoice = true
        options.watch = true
        let session = try await agents.sessions.create(options)
        return VoiceSession(session, holding: .owned)
    }

    /// Joins a call an agent is already on, without creating a session.
    ///
    /// `sessionID` is the id the router holds the session by, which is what the events socket
    /// addresses. A session this device did not open is not found, since reading one is
    /// reading a conversation.
    public static func attach(
        agents: StreamAgents,
        sessionID: String,
        tools: [AgentTool] = []
    ) async throws -> VoiceSession {
        let session = try await agents.sessions.attach(sessionID, tools: tools)
        return VoiceSession(session, holding: .watching)
    }

    /// Resumes an existing voice session by `sessionID`.
    ///
    /// Equivalent to ``attach(agents:sessionID:tools:)``.
    public static func resume(
        agents: StreamAgents,
        sessionID: String,
        tools: [AgentTool] = []
    ) async throws -> VoiceSession {
        try await attach(agents: agents, sessionID: sessionID, tools: tools)
    }

    /// Joins the call of a session that already has voice on, on that session: a chat moved onto
    /// its call with `startVoice()`. There is no second socket: the chat's runs its tools and holds
    /// its approvals, and is resumed as a text session's is, since the conversation outlives the
    /// call. Leaving leaves the call only, and the session goes on being followed; `end()` closes
    /// it. Throws `configuration` for a session held in writing, which has no call to join.
    public convenience init(_ session: AgentSession) throws {
        guard !session.session.callID.isEmpty else {
            throw AgentsError.configuration(
                "this conversation is held in writing, so there is no call to join: start voice with "
                    + "session.startVoice() first")
        }
        self.init(session, holding: .handed)
    }

    init(_ session: AgentSession, holding: Holding) {
        self.session = session
        self.holding = holding
        following = session.objectWillChange.sink { [weak self] _ in self?.objectWillChange.send() }
    }

    /// Nobody holds the voice session any more, so nothing else would hang up: the call is
    /// left, and `session` is left as it is. Released with it, unless whoever handed it over
    /// still holds it, it closes its socket and leaves the session running, as `leave()` leaves
    /// one this device attached to.
    deinit {
        joined.withLock { $0 }?.leave()
    }

    /// Joins the call from this device.
    ///
    /// The agent is already there: it joined when the session was created. This is the other
    /// half of the conversation arriving. The microphone is on; the camera is off unless
    /// `camera` is true.
    ///
    /// A camera starts on the back lens, since what an agent is being shown is whatever the
    /// caller is pointing at. Both are join settings rather than changed afterwards, so no
    /// front-facing frame is ever published.
    ///
    /// It joins on the `StreamVideo` handed over with `use`, or else on one built for the
    /// agents' key and user, which every voice session then shares. One handed over for somebody
    /// other than the user set is refused in `failure`, and so is one once no user is set, as
    /// after signing out: it can only be the last user's.
    ///
    /// A join while one is under way, or after the call is joined, does nothing. One after
    /// `leave` or `end`, which are for good, joins nothing either, and says so in `failure`.
    /// Leaving while it is under way wins: whatever it joined is left again. A join that failed
    /// or was cancelled leaves what it joined too, and can be tried again.
    public func join(camera: Bool = false) async {
        guard let generation = phase.join() else {
            if phase.step == .leaving || phase.step == .ended {
                // Not a silent no-op: a view that left on disappearing and joins again on
                // appearing would otherwise show nothing happening, and never why.
                failure = AgentsError.configuration(
                    "this voice session has left its call; start or attach a voice session again")
            }
            return
        }
        // The call from when Stream starts joining it. Unless it became `call`, because joining
        // failed, was cancelled or lost to a leave, it is left again rather than kept open with
        // its microphone on and nobody to hang it up.
        var joining: Call?
        defer {
            if let joining, joining !== call {
                stopLooking(joining)
                joining.leave()
            }
        }
        do {
            let backend = session.backend
            let video = try await backend.shared(
                kind, open: { build(backend, $0) }, disconnect: { await $0.disconnect() })
            try backend.check("video", connectedAs: video.user.id, opening: "call")
            guard phase.isCurrent(generation) else { return }

            let call = video.call(callType: session.session.callType, callId: session.session.callID)
            joining = call
            // Created rather than only joined: which of the two arrives first is a race, and
            // the agent's own join creates it the same way.
            try await call.join(
                create: true,
                callSettings: CallSettings(videoOn: camera, cameraPosition: .back))
            guard phase.isCurrent(generation) else { return }
            if camera {
                try await call.camera.enable()
                look(through: call)
            } else {
                try await call.camera.disable()
            }
            try await call.microphone.enable()
            // Remote audio plays through the audio session on its own once joined, but out of
            // the earpiece. An agent you talk to hands-free wants the speaker.
            try await call.speaker.enableSpeakerPhone()
            // Stream's device calls above do not throw when the task is cancelled, so a join
            // cancelled since `call.join` is caught here, before it is published.
            try Task.checkCancellation()
            guard phase.joined(generation) else { return }
            self.call = call
            isCameraEnabled = camera
            failure = nil
        } catch {
            if phase.failed(generation), let failure = AgentsError(reporting: error) {
                self.failure = failure
            }
        }
    }

    /// Turns this device's microphone on or off. The agent stays on the call either way.
    public func setMuted(_ muted: Bool) async {
        guard let call else { return }
        let generation = phase.generation
        do {
            try await muted ? call.microphone.disable() : call.microphone.enable()
            // Left meanwhile: there is no call to be muted on, and one unmuted as it was left is
            // not left listening.
            guard phase.isCurrent(generation) else {
                if !muted {
                    try? await call.microphone.disable()
                }
                return
            }
            isMuted = muted
        } catch {
            if phase.isCurrent(generation), let failure = AgentsError(reporting: error) {
                self.failure = failure
            }
        }
    }

    /// Turns this device's camera on or off. Re-enabling keeps the back lens.
    ///
    /// While it is on, the agent can look through it: its vision skill asks for what the
    /// camera showed when a question was put, and `session` answers with those frames.
    public func setCameraEnabled(_ enabled: Bool) async {
        guard let call else { return }
        let generation = phase.generation
        do {
            if enabled {
                if call.camera.direction != .back {
                    try await call.camera.flip()
                    // Left while it flipped: nothing to turn on.
                    guard phase.isCurrent(generation) else { return }
                }
                try await call.camera.enable()
                // Left while the camera was turning on: it goes off again, and nothing looks
                // through a call this device is no longer on.
                guard phase.isCurrent(generation) else {
                    try? await call.camera.disable()
                    return
                }
                look(through: call)
            } else {
                try await call.camera.disable()
                stopLooking(call)
            }
            isCameraEnabled = enabled
        } catch {
            if phase.isCurrent(generation), let failure = AgentsError(reporting: error) {
                self.failure = failure
            }
        }
    }

    /// Leaves this device's RTC call, and does to `session` what how it came says: one `start`
    /// opened is closed, ending the session; one `attach` opened stops being followed and is
    /// left running; one handed over with `VoiceSession(_:)` is left as it was, still followed,
    /// since whoever handed it over carries on with it. After leaving, `join()` does nothing:
    /// another call needs another `VoiceSession`.
    public func leave() async {
        await leaveCall(holding)
    }

    /// Hangs up: leaves the RTC call and ends the agent session, however it came.
    /// After hanging up, `join()` does nothing: another call needs another `VoiceSession`.
    public func end() async {
        await leaveCall(.owned)
    }

    /// Samples the call's camera for the agent, and lets `session` answer with what it showed.
    private func look(through call: Call) {
        call.setVideoFilter(frames.filter)
        session.cameraFrames = frames
    }

    private func stopLooking(_ call: Call?) {
        call?.setVideoFilter(nil)
        frames.clear()
        session.cameraFrames = nil
    }

    /// Leaves the call, then does to `session` what leaving one held as `held` does.
    private func leaveCall(_ held: Holding) async {
        phase.leave()
        stopLooking(call)
        call?.leave()
        call = nil
        isCameraEnabled = false
        switch held {
        case .owned:
            await session.close()
        case .watching:
            await session.detach()
        case .handed:
            break
        }
        phase.left()
    }
}

extension CameraFrames {
    /// The filter the call's camera runs through, which keeps a frame now and then and leaves
    /// each one as it was.
    fileprivate var filter: VideoFilter {
        VideoFilter(id: "vision-agents-frames", name: "Frames the agent may look at") { [weak self] input in
            self?.offer(input.originalImage.oriented(input.originalImageOrientation))
            return input.originalImage
        }
    }
}

/// A client for the agents' user. The token provider is what the SDK calls when the token
/// expires, an hour in, so asking the agents again is what keeps a long call from dropping.
private func build(_ backend: Backend, _ credentials: StreamCredentials) -> StreamVideo {
    StreamVideo(
        apiKey: credentials.apiKey,
        user: credentials.user,
        token: UserToken(rawValue: credentials.token),
        tokenProvider: { result in
            Task {
                do {
                    result(.success(UserToken(rawValue: try await backend.streamCredentials(refresh: true).token)))
                } catch {
                    result(.failure(error))
                }
            }
        })
}
