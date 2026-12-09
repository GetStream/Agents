import { StateStore } from "@stream-io/state-store";
import type { Call, StreamVideoClient, StreamVideoParticipant } from "@stream-io/video-client";

import { ConfigurationError, callFailure, type StreamAgentsError } from "./errors/index.js";
import { CameraFrames, type CameraTrackSampler, cameraTrackSampler } from "./frames.js";
import type { Client } from "./client.js";
import type { AgentHandle } from "./handle.js";
import { publishChanged } from "./publish.js";
import { Session } from "./session.js";
import { isLive } from "./session-state.js";
import type { SessionState } from "./state-types.js";
import type { CreateSessionOptions } from "./sessions.js";

/**
 * How long an utterance the session says has started may go unheard on the call before the
 * agent is taken to be done thinking anyway. The call reports a speaker a few hundred
 * milliseconds after the audio starts, and not at all for audio too quiet to count.
 */
const VOICE_DETECTION_MS = 1_500;

/**
 * What the agent is doing, as a voice visualization shows it: the states `VoiceGlow` and
 * `VoiceWave` in `stream-chat-react/ai-components` take.
 */
export type VoiceStatus = "connecting" | "idle" | "listening" | "thinking" | "speaking";

/** A call with an agent, as one value: `voice.state`. */
export type VoiceSessionState = {
  /** The call this device is on, once it has joined. */
  readonly call: Call | undefined;
  /** The `StreamVideoClient` the call was joined on, for `<StreamVideo client>`. */
  readonly client: StreamVideoClient | undefined;
  /** What the agent is doing, as a voice visualization shows it. */
  readonly status: VoiceStatus;
  /**
   * Whether this device's microphone is off: what was asked for before joining, and what the
   * call itself says once on it, whoever changed it.
   */
  readonly isMuted: boolean;
  /** Whether this device's camera is on, as the call itself says once on it. */
  readonly isCameraEnabled: boolean;
  /**
   * Why joining, the microphone or the camera failed, or why the session ended under the call:
   * always one of this package's errors, what Stream Video or the browser threw being a
   * `CallFailedError` with it as `cause`.
   */
  readonly failure: StreamAgentsError | undefined;
};

/**
 * A spoken conversation: the agent on a call, and this device on the same call.
 *
 * Two things happen, in this order:
 *
 * 1. The router starts a session with voice on, which puts the agent on the session's own
 *    call, `agent:<session id>`.
 * 2. Stream's Video SDK joins that call as the user `setUser` named, with `join()`.
 *
 * The transcript comes over the session socket and into its Chat channel rather than out of
 * the call, so `session` is the same `Session` a text conversation uses: `session.chat()`
 * opens its transcript.
 *
 * Playing the agent is the page's: `<ParticipantsAudio />` from `@stream-io/video-react-sdk`
 * in React, or `call.bindAudioElement` for each remote participant without one. Start it from
 * a click, since a browser plays audio and asks for the microphone only after one.
 *
 * `state` is the call as one value, to follow with `subscribeWithSelector`, or in React:
 *
 * ```ts
 * const shown = ({ call, isMuted, status }: VoiceSessionState) => ({ call, isMuted, status });
 * const { call, isMuted, status } = useStateStore(voice.state, shown);
 * ```
 */
export class VoiceSession {
  /** The conversation: the transcript, and what the agent is doing. */
  readonly session: Session;
  /**
   * The call as one value: the call and the client it was joined on, what the agent is doing,
   * whether this device's microphone and camera are on, and why something last failed.
   *
   * `status` is connecting until joined, and while joining again; speaking while somebody else
   * on the call is heard, which is the agent; listening while this device is heard or the agent
   * is transcribing; thinking while it answers, its skills work, or its reply waits for its
   * voice; idle otherwise, once a join has failed, and once this device has left. `failure` is
   * why joining, muting or the camera last failed: each of those still rejects, this is the
   * same error kept for a page to show, and the next of them that works clears it.
   */
  readonly state = new StateStore<VoiceSessionState>(
    Object.freeze({
      call: undefined,
      client: undefined,
      status: "connecting",
      isMuted: false,
      isCameraEnabled: false,
      failure: undefined,
    }),
  );

  /**
   * How this device holds the session: `owned` when `start` created it, `handed` when it came
   * with `of`, `watching` when `attach` opened a watcher of its own. Leaving closes only an owned
   * session, and stops an attached watcher without ending the conversation.
   */
  private readonly holding: "owned" | "handed" | "watching";
  /** What the camera showed lately, while it is on, for the agent to look at. */
  private readonly frames = new CameraFrames();
  /** What stops the agent being answered from `frames`, while it is. */
  private stopShowing: (() => void) | undefined;
  /**
   * Where this device is with the call. Ready, before it has joined, shows as connecting, and
   * so does joining; a failed join, leaving and having left show as idle. A join or a leave
   * under way is `done`, which the next one waits on, so a leave never closes the session
   * under a join asked for after it. A join not dialling yet also keeps the leave it waits on,
   * `left`, which is all a leave asked for before it dials has to wait for.
   */
  private phase:
    | { readonly kind: "ready" | "joined" | "failed" | "left" }
    | { readonly kind: "joining"; readonly done: Promise<void>; readonly left?: Promise<void> | undefined }
    | { readonly kind: "leaving"; readonly done: Promise<void> } = { kind: "ready" };
  /**
   * Moved on each time this device leaves a call, so what the microphone or the camera finish
   * doing for that call after it was left lands nowhere: not in the snapshot, nor on a call
   * joined since.
   */
  private generation = 0;
  /**
   * The join whose call is being dialled, if any. A leave does not wait on it, since dialling
   * can stall for as long as the network does: the leave moves `generation` on instead, and the
   * join hangs up whatever it lands on.
   */
  private dialling: Promise<void> | undefined;
  /** The call the last flow ended on, so a later one is joined on a fresh instance of it. */
  private previous: Call | undefined;
  private remoteSpeaking = false;
  private localSpeaking = false;
  /** Set while an utterance has started and the call has not heard it yet. */
  private starting: ReturnType<typeof setTimeout> | undefined;
  private readonly stops: (() => void)[] = [];
  private sampler: { stop(): void } | undefined;

  private constructor(session: Session, holding: "owned" | "handed" | "watching") {
    this.session = session;
    this.holding = holding;
  }

  /**
   * Starts an agent on a new session's own call, `agent:<session id>`, and prepares to join
   * it. It resolves once the agent is there.
   *
   * ```ts
   * const voice = await VoiceSession.start(api.agent("my-agent"));
   * await voice.join();
   * ```
   */
  static async start(agent: AgentHandle, options: CreateSessionOptions = {}): Promise<VoiceSession> {
    const session = await agent.sessions.create({ interim: true, ...options, start_voice: true });
    return new VoiceSession(session, "owned");
  }

  /**
   * Joins the call of a session that already has voice on, by its id alone, as the phones do:
   * one opened in another tab, or switched to voice by the page's own chat. It watches the
   * session with a socket of its own that runs no tools, so the chat's watcher stays the one
   * that runs them. Leaving stops that watcher and leaves the session running; `end` closes it.
   */
  static async attach(
    client: Client,
    sessionId: string,
    options: { readonly interim?: boolean } = {},
  ): Promise<VoiceSession> {
    const created = await client.get("/v1/agents/sessions/{id}", { path: { id: sessionId } });
    const session = await Session.watching(client, created, { interim: options.interim ?? true });
    if (!session.state.getLatestValue().isOnCall) {
      await session.detach();
      throw new ConfigurationError(
        "this conversation is held in writing, so there is no call to join: start voice with " +
          "session.voice.start() first",
      );
    }
    return new VoiceSession(session, "watching");
  }

  /** `attach`, under the name the Swift and Kotlin SDKs give it. */
  static resume(client: Client, sessionId: string, options: { readonly interim?: boolean } = {}): Promise<VoiceSession> {
    return VoiceSession.attach(client, sessionId, options);
  }

  /**
   * Joins the call of a session that already has voice on: one switched over with
   * `session.voice.start()`, or carried on with `sessions.attach(id)`. Leaving it leaves the
   * session running; `end` closes it.
   */
  static of(session: Session): VoiceSession {
    if (!session.state.getLatestValue().isOnCall) {
      throw new ConfigurationError(
        "this conversation is held in writing, so there is no call to join: start voice with " +
          "session.voice.start() first",
      );
    }
    return new VoiceSession(session, "handed");
  }

  /**
   * Joins the call from this device, with the microphone on. The camera is off unless
   * `camera` is true, and then starts on the back lens where there is one, since what an agent
   * is shown is whatever the caller points at. Both are set before joining, so nothing else
   * is ever published.
   *
   * It joins on the `StreamVideoClient` handed over with `client.use`, or else on one built for
   * the client's key and user, which every session shares. Joining twice joins once: a second
   * call while the first is under way waits for it. A failed join rejects, and can be tried
   * again. A join while leaving waits until the call is left, and then joins only if leaving
   * left the session running. A leave asked for before a join has started dialling wins: that
   * join resolves without dialling, as in the Swift and Kotlin SDKs, so the state's `call`
   * stays undefined and its `status` idle. So does a join a leave was asked during, once it has hung up the call
   * it landed on. Read those, not the promise, to tell whether this device is on the call.
   */
  join(options: { camera?: boolean } = {}): Promise<void> {
    const phase = this.phase;
    if (phase.kind !== "leaving" && !isLive(this.session.state.getLatestValue())) {
      const cause = ended(this.session.state.getLatestValue());
      if (phase.kind === "ready") {
        // It never joined and now cannot, so it is not connecting any more.
        this.phase = { kind: "failed" };
        this.failed(cause);
      }
      return Promise.reject(cause);
    }
    if (phase.kind === "joining") {
      return phase.done;
    }
    if (phase.kind === "joined") {
      return Promise.resolve();
    }
    // A join left while it was dialling may still be landing, and it hangs up what it lands on.
    // Dialling again before it has would have two calls of the same id in the video client at
    // once, the stale one's leave taking the new one's place there with it.
    const stale = this.dialling?.catch(() => undefined);
    const left = phase.kind === "leaving" ? phase.done.catch(() => undefined) : undefined;
    const after = Promise.all([left, stale]);
    const done: Promise<void> = after.then(async () => {
      if (!("done" in this.phase) || this.phase.done !== done) {
        // A leave was asked for after this join and before it dialled: leaving wins, and a call
        // dialled now would only be hung up again by it.
        return;
      }
      if (!isLive(this.session.state.getLatestValue())) {
        const cause = ended(this.session.state.getLatestValue());
        this.moved(done, { kind: "left" });
        this.failed(cause);
        throw cause;
      }
      const generation = this.generation;
      this.dialling = done;
      try {
        await this.connect(options.camera ?? false, generation);
      } catch (cause) {
        if (generation !== this.generation) {
          // Left while dialling: how a join nobody wants any more failed is not news.
          return;
        }
        this.moved(done, { kind: "failed" });
        this.failed(cause);
        throw cause;
      } finally {
        if (this.dialling === done) {
          this.dialling = undefined;
        }
      }
      this.moved(done, { kind: "joined" });
    });
    this.phase = { kind: "joining", done, left };
    return done;
  }

  /**
   * Turns this device's microphone off or on. The agent stays on the call either way. Before
   * the call is joined it says how to join: muted, the microphone is never turned on. On the
   * call, `isMuted` is what the call says, whoever turned it off.
   */
  async setMuted(muted: boolean): Promise<void> {
    const call = this.state.getLatestValue().call;
    if (!call) {
      this.change({ isMuted: muted });
      return;
    }
    const generation = this.generation;
    try {
      await (muted ? call.microphone.disable() : call.microphone.enable());
    } catch (cause) {
      if (generation === this.generation) {
        this.failed(cause);
      }
      throw cause;
    }
    if (generation !== this.generation) {
      // Left meanwhile: not left listening on a call this device is no longer on.
      if (!muted) {
        await call.microphone.disable().catch(() => undefined);
      }
      return;
    }
    this.change({ failure: undefined });
  }

  /**
   * Turns this device's camera on or off. Turning it on picks the back lens again.
   *
   * While it is on, the agent can look through it: its vision skill asks for what the camera
   * showed when a question was put, and `session` answers with those frames.
   */
  async setCameraEnabled(enabled: boolean): Promise<void> {
    const call = this.state.getLatestValue().call;
    if (!call) {
      return;
    }
    const generation = this.generation;
    const stale = () => generation !== this.generation;
    try {
      if (enabled) {
        await call.camera.selectDirection("back", { enableCamera: false });
        if (stale()) {
          return;
        }
        await call.camera.enable();
        if (stale()) {
          // Not left filming on a call this device is no longer on.
          await call.camera.disable().catch(() => undefined);
          return;
        }
      } else {
        await call.camera.disable();
        if (stale()) {
          return;
        }
      }
    } catch (cause) {
      if (!stale()) {
        this.failed(cause);
      }
      throw cause;
    }
    this.change({ failure: undefined });
  }

  /**
   * Leaves the call. Closes the session too when `start` created it; a session handed over
   * with `of` is left running, for whoever else is on it.
   */
  leave(): Promise<void> {
    return this.hangUp(this.holding === "owned" ? "close" : this.holding === "watching" ? "stop-watching" : "keep");
  }

  /** Hangs up: leaves the call and ends the session, whoever started it. */
  end(): Promise<void> {
    return this.hangUp("close");
  }

  /**
   * Dials the call. A leave asked for meanwhile moves `generation` on from `generation` without
   * waiting for this; what this then lands on is hung up here rather than published.
   */
  private async connect(camera: boolean, generation: number): Promise<void> {
    const stale = () => generation !== this.generation;
    // Joining again after leaving, or after a join failed, is connecting again.
    this.change({});
    const video = await this.session.video();
    if (stale()) {
      return;
    }
    const client = video.client as unknown as StreamVideoClient;
    // One Call is one join: after a failed join or a leave, the next one is a fresh instance.
    const call = this.previous
      ? client.call(this.previous.type, this.previous.id)
      : (video.call as Call);
    this.previous = call;
    let muted = false;

    try {
      if (camera) {
        // Does nothing where the browser cannot tell lenses apart, such as on a laptop.
        await call.camera.selectDirection("back", { enableCamera: false });
        await call.camera.enable();
      } else {
        await call.camera.disable();
      }
      // Muted before joining stays muted: a microphone turned on here would be published. Read
      // now rather than as dialling began: muted while the camera came up is muted too.
      muted = this.state.getLatestValue().isMuted;
      await (muted ? call.microphone.disable() : call.microphone.enable());
      // Created rather than only joined: which of this device and the agent arrives first is
      // a race, and the agent's own join creates it the same way.
      await call.join({ create: true });
    } catch (cause) {
      // Not left holding the microphone or the camera for a call this device never got on.
      await Promise.allSettled([call.microphone.disable(), call.camera.disable()]);
      throw cause;
    }
    if (stale()) {
      // Left while this dialled: hung up, and not left listening or filming, rather than shown
      // as joined on a call that whoever left it is no longer on.
      await Promise.allSettled([call.microphone.disable(), call.camera.disable()]);
      await call.leave().catch(() => undefined);
      return;
    }

    const wanted = this.state.getLatestValue().isMuted;
    this.change({ call, client, isMuted: muted, isCameraEnabled: camera, failure: undefined });
    // From here the microphone and the camera are as the call says they are.
    this.follow(call);
    if (wanted !== muted) {
      // Muted or unmuted while dialling. A failure is kept in the snapshot by setMuted.
      void this.setMuted(wanted).catch(() => undefined);
    }
    // The session may have ended while this dialled, before anything here was following it.
    this.sessionChanged();
  }

  /** Keeps what went wrong for the snapshot, as one of this package's errors whatever was thrown. */
  private failed(cause: unknown): void {
    this.change({ failure: callFailure(cause) });
  }

  /** Follows who is speaking on the call and what the conversation is doing, for `status`. */
  private follow(call: Call): void {
    const remote = call.state.remoteParticipants$.subscribe((participants) => {
      this.remoteSpeaking = participants.some(speaking);
      if (this.remoteSpeaking) {
        this.heardOnCall();
      }
      this.change({});
    });
    const local = call.state.localParticipant$.subscribe((participant) => {
      this.localSpeaking = participant ? speaking(participant) : false;
      this.change({});
    });
    let utterance = this.session.state.getLatestValue().speech?.synthesisId;
    const session = this.session.state.subscribeWithSelector(followed, ({ speech }, before) => {
      if (before === undefined) {
        // Where the session is as the call is joined, which `status` reads for itself.
        return;
      }
      const started = speech?.synthesisId;
      if (started !== undefined && started !== utterance) {
        utterance = started;
        this.voiceStarting();
      }
      this.sessionChanged();
      this.change({});
    });
    // The call's own word on this device's microphone and camera, whoever turned them on or
    // off: this, or a control of the Video SDK's the page shows beside it.
    const microphone = call.microphone.state.status$.subscribe((status) => {
      if (status !== undefined) {
        this.change({ isMuted: status !== "enabled" });
      }
    });
    const camera = call.camera.state.status$.subscribe((status) => {
      if (status === undefined) {
        return;
      }
      // While it is on, the agent can ask what it showed.
      if (status === "enabled") {
        this.look(call);
      } else {
        this.stopLooking();
      }
      this.change({ isCameraEnabled: status === "enabled" });
    });
    this.stops.push(
      () => remote.unsubscribe(),
      () => local.unsubscribe(),
      () => microphone.unsubscribe(),
      () => camera.unsubscribe(),
      session,
      () => this.heardOnCall(),
    );
  }

  /**
   * An utterance has started, by the session's word, and the call has not heard it yet: the
   * call says who is speaking a moment after the audio starts. Still thinking until it does,
   * or until `VOICE_DETECTION_MS` says it is not going to.
   */
  private voiceStarting(): void {
    if (this.remoteSpeaking) {
      return;
    }
    clearTimeout(this.starting);
    this.starting = setTimeout(() => {
      this.starting = undefined;
      this.change({});
    }, VOICE_DETECTION_MS);
  }

  /**
   * The session stopped being live under the call, which `status` alone would show as idle.
   * Ended normally, the conversation is over and so is the call: it is left. A socket that
   * dropped is not proof of that, since the router may still hold the call with the agent on
   * it, so the call is kept and only the failure is shown.
   */
  private sessionChanged(): void {
    const session = this.session.state.getLatestValue();
    const { connection } = session;
    // One never watched has no socket to lose, and goes on until it is closed.
    if (connection.kind !== "disconnected" || isLive(session) || !this.state.getLatestValue().call || this.phase.kind === "leaving") {
      return;
    }
    // A page that let go of the session ended only its own socket: the router keeps the call
    // going while voice is on, so this device stays on it.
    if (connection.reason === "detached") {
      return;
    }
    if (connection.cause) {
      this.change({ failure: callFailure(connection.cause) });
      return;
    }
    void this.hangUp("keep", ended(session)).catch(() => undefined);
  }

  /** The agent is heard on the call, or this device left it: nothing is starting any more. */
  private heardOnCall(): void {
    clearTimeout(this.starting);
    this.starting = undefined;
  }

  /**
   * Leaves once the leave under way is over, and is what a join asked for meanwhile waits on.
   * A join already dialling is not waited on: it may never answer, and it hangs up whatever it
   * lands on by itself. Nor is one not dialling yet, which leaving cancels: only the leave it
   * was waiting on is, since the stale dial it may also wait on may never answer either.
   * `failure` is why, when nobody asked.
   */
  private hangUp(then: "close" | "stop-watching" | "keep", failure?: StreamAgentsError): Promise<void> {
    const phase = this.phase;
    const before =
      phase.kind === "leaving" ? phase.done : phase.kind === "joining" && phase.done !== this.dialling ? phase.left : undefined;
    const done: Promise<void> = this.leaveCall(before, then, failure).finally(() =>
      this.moved(done, { kind: "left" }),
    );
    this.phase = { kind: "leaving", done };
    return done;
  }

  private async leaveCall(
    before: Promise<void> | undefined,
    then: "close" | "stop-watching" | "keep",
    failure: StreamAgentsError | undefined,
  ): Promise<void> {
    await before?.catch(() => undefined);
    const call = this.state.getLatestValue().call;
    this.generation++;
    this.stopLooking();
    for (const stop of this.stops.splice(0)) {
      stop();
    }
    this.remoteSpeaking = false;
    this.localSpeaking = false;
    this.state.next(
      Object.freeze({
        call: undefined,
        client: undefined,
        status: "idle",
        isMuted: false,
        isCameraEnabled: false,
        failure,
      }),
    );
    try {
      await call?.leave();
    } finally {
      if (then === "close") {
        await this.session.close();
      } else if (then === "stop-watching") {
        await this.session.detach();
      }
    }
  }

  /** Samples the call's camera for the agent, and lets `session` answer with what it showed. */
  private look(call: Call): void {
    this.sampler?.stop();
    this.sampler = startSampling(call, this.frames);
    this.stopShowing ??= this.session.provideCameraFrames(this.frames);
  }

  private stopLooking(): void {
    this.sampler?.stop();
    this.sampler = undefined;
    this.frames.clear();
    this.stopShowing?.();
    this.stopShowing = undefined;
  }

  /** Moves on from the join or the leave that `from` is, unless another has been asked for since. */
  private moved(from: Promise<void>, to: { readonly kind: "joined" | "failed" | "left" }): void {
    if ("done" in this.phase && this.phase.done === from) {
      this.phase = to;
    }
  }

  private status(joined: boolean): VoiceStatus {
    if (!joined) {
      return this.phase.kind === "ready" || this.phase.kind === "joining" ? "connecting" : "idle";
    }
    // Speaking comes from the call: a reply is written before it is spoken, and is done
    // before the agent stops talking. Until it is heard, the agent is still thinking.
    if (this.remoteSpeaking) {
      return "speaking";
    }
    if (this.localSpeaking) {
      return "listening";
    }
    const { activity, isAwaitingSpeech } = this.session.state.getLatestValue();
    switch (activity.kind) {
      case "listening":
        return "listening";
      case "responding":
      case "working":
        return "thinking";
      default:
        return isAwaitingSpeech || this.starting !== undefined ? "thinking" : "idle";
    }
  }

  /** Applies `patch` and works `status` out again, publishing only if anything moved. */
  private change(patch: Partial<Omit<VoiceSessionState, "status">>): void {
    const merged = { ...this.state.getLatestValue(), ...patch };
    publishChanged(this.state, { ...merged, status: this.status(merged.call !== undefined) });
  }
}

function speaking(participant: StreamVideoParticipant): boolean {
  return participant.isSpeaking === true;
}

/** What a call reads of its session's state. */
const followed = ({ activity, speech, isAwaitingSpeech, connection }: SessionState) => ({
  activity,
  speech,
  isAwaitingSpeech,
  connection,
});

/**
 * Why a call cannot go on: its session ended, or was let go of when the person it was opened as
 * signed out, which leaves the conversation going for their other devices.
 */
function ended({ connection }: Pick<SessionState, "connection">): ConfigurationError {
  if (connection.kind === "disconnected" && connection.reason === "signed_out") {
    return new ConfigurationError(
      "the person this session was opened as signed out, so this device left its call, which " +
        "goes on for their other devices: carry the conversation on with sessions.attach(id) " +
        "as whoever is signed in now",
    );
  }
  return new ConfigurationError("this session has ended; start or attach a voice session again");
}

/**
 * Samples the call's own camera into `frames`: drawn in the page where there is a DOM, else
 * through the sampler the React Native package registered. Undefined where there is neither.
 */
function startSampling(call: Call, frames: CameraFrames): { stop(): void } | undefined {
  if (typeof document !== "undefined") {
    return new FrameSampler(call, frames);
  }
  const sample = cameraTrackSampler();
  return sample ? new TrackSampler(call, frames, sample) : undefined;
}

/**
 * Hands each video track the camera publishes to a registered sampler, and keeps what it
 * samples until stopped. A new track, as when the camera comes back on, is sampled in place of
 * the last.
 */
class TrackSampler {
  private readonly stream: { unsubscribe(): void };
  private stopTrack: (() => void) | undefined;
  private stopped = false;

  constructor(call: Call, frames: CameraFrames, sample: CameraTrackSampler) {
    this.stream = call.camera.state.mediaStream$.subscribe((stream) => {
      this.stopTrack?.();
      this.stopTrack = undefined;
      const track = stream?.getVideoTracks()[0];
      if (track && !this.stopped) {
        this.stopTrack = sample(track, (jpeg, capturedAt) => {
          // A camera turned off while this was encoding showed nothing the agent should see.
          if (!this.stopped) {
            frames.record(jpeg, capturedAt);
          }
        });
      }
    });
  }

  stop(): void {
    this.stopped = true;
    this.stream.unsubscribe();
    this.stopTrack?.();
    this.stopTrack = undefined;
  }
}

/**
 * Keeps a frame of the call's own camera twice a second, scaled down and encoded as JPEG,
 * for the agent to look at. Draws the camera's stream into a video element nobody sees, and
 * that onto a canvas.
 */
class FrameSampler {
  private timer: ReturnType<typeof setInterval> | undefined;
  private readonly video: HTMLVideoElement;
  private readonly canvas: HTMLCanvasElement;
  private readonly stream: { unsubscribe(): void };
  private busy = false;
  private stopped = false;

  constructor(call: Call, private readonly frames: CameraFrames) {
    this.video = document.createElement("video");
    this.video.muted = true;
    this.video.playsInline = true;
    this.canvas = document.createElement("canvas");
    this.stream = call.camera.state.mediaStream$.subscribe((stream) => {
      this.video.srcObject = stream ?? null;
      if (stream) {
        this.video.play().catch(() => undefined);
      }
    });
    this.timer = setInterval(() => void this.capture(), CameraFrames.every);
  }

  stop(): void {
    this.stopped = true;
    clearInterval(this.timer);
    this.timer = undefined;
    this.stream.unsubscribe();
    this.video.srcObject = null;
  }

  private async capture(): Promise<void> {
    const { videoWidth: width, videoHeight: height } = this.video;
    if (this.busy || width === 0 || height === 0) {
      return;
    }
    this.busy = true;
    const capturedAt = Date.now();
    try {
      const scale = Math.min(1, CameraFrames.longestSide / Math.max(width, height));
      this.canvas.width = Math.round(width * scale);
      this.canvas.height = Math.round(height * scale);
      this.canvas.getContext("2d")?.drawImage(this.video, 0, 0, this.canvas.width, this.canvas.height);
      const blob = await new Promise<Blob | null>((resolve) =>
        this.canvas.toBlob(resolve, "image/jpeg", CameraFrames.quality),
      );
      // A camera turned off while this was encoding showed nothing the agent should see.
      if (blob && !this.stopped) {
        this.frames.record(base64(new Uint8Array(await blob.arrayBuffer())), capturedAt);
      }
    } finally {
      this.busy = false;
    }
  }
}

function base64(bytes: Uint8Array): string {
  let binary = "";
  for (let index = 0; index < bytes.length; index += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(index, index + 0x8000));
  }
  return btoa(binary);
}
