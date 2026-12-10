import { StateStore } from "@stream-io/state-store";

import { followRewinds, heldIds, pruneRewound } from "./branches.js";
import type { Client, Schemas } from "./client.js";
import {
  ConfigurationError,
  EventsOverrunError,
  RouterError,
  SocketClosedError,
  SocketSilentError,
  ToolCallNotYoursError,
  reportListenerError,
} from "./errors/index.js";
import { CameraFrames } from "./frames.js";
import { agentsLoggerSystem, described, type ScopedLogger } from "./logger.js";
import {
  type ConnectionState,
  deviceNetwork,
  type Network,
  HEALTHCHECK_INTERVAL_MS,
  RECONNECT_DEFAULTS,
  type ReconnectOptions,
  type Resumption,
  reconnectDelay,
  reconnectOptionsOf,
  timeoutSignal,
  wait,
  Watchdog,
} from "./reconnect.js";
import { Responses, createResponse, randomUUID, type CreateResponseOptions } from "./responses.js";
import { Socket, type Frame, flag, nested, number, text } from "./socket.js";
import { SessionFold, isLive, type SessionInput } from "./session-state.js";
import { Speech } from "./speech.js";
import type { SessionState } from "./state-types.js";
import type { ChatClient, VideoClient } from "./stream.js";
import { Holds, socketLine, toolCallContextOf } from "./tool_line.js";
import { anySignal, type ToolApproval, Tools } from "./tools.js";

/** The router's healthcheck interval when a healthcheck names none. */
const DEFAULT_HEALTHCHECK_MS = 10_000;

/**
 * How many events are held for one reader of `events()` that has not taken them yet, and for
 * the first reader while there is none.
 *
 * Past this a reader is ended rather than the socket stalled or a hole left in what it reads,
 * as Swift's are; while nobody reads, the oldest is dropped, since a conversation nobody is
 * watching should still be held. A tool call is answered by the session's own loop rather than
 * by whoever is iterating, so neither ever drops a turn.
 */
const BUFFERED_EVENTS = 256;

/**
 * How recent a question a socket that came back says was interrupted is asked once more: one
 * interrupted while the phone was put away is not answered when the app comes back hours later.
 */
const ASK_AGAIN_WITHIN_MS = 5 * 60_000;

/** How long `close()` lets a question being asked again reach the router before giving it up. */
const ASK_AGAIN_CLOSE_WAIT_MS = 2_000;

/** The states a question is over in, which it is never moved out of. */
const SETTLED: ReadonlySet<string> = new Set(["completed", "cancelled", "interrupted", "failed"]);

/**
 * How long what a socket that came back missed is waited for before it is shown without the
 * rest. The router sends it at once, so this only matters when its last frame never comes.
 */
const REPLAY_SETTLE_MS = 300;

/**
 * How long `voice.start()` and `voice.stop()` wait for the socket to agree with the router's
 * answer, when a `joined` frame read while the request was out said otherwise. The router sends
 * the frame for the change it answered as it makes it, so this only matters when that frame is
 * lost, or the change was undone at once from another device.
 */
const ON_CALL_SETTLE_MS = 3_000;

/** A socket that will not come back by itself, and why. */
type Disconnected = Extract<ConnectionState, { kind: "disconnected" }>;

/** What a socket that came back missed, while it is still arriving. */
interface Replay {
  /** The cursor of the last frame missed. */
  readonly until: string;
  /** The events of what arrived so far, told once all of it is in the state. */
  readonly events: SessionEvent[];
  readonly timer: ReturnType<typeof setTimeout>;
}

/** One caller's `events()`: what arrived for it, and how to tell it more has. */
interface Reader {
  queue: SessionEvent[];
  wake: (() => void) | undefined;
  /** Fallen too far behind: it throws once it has read what it holds. */
  behind: boolean;
  /**
   * How many more than the bound it may hold: what a replay told it at once, given back as it
   * reads. A reader that reads along is not behind for a replay, nor for what follows it before
   * it has had the chance to read the replay.
   */
  room: number;
}

/** A call of one of the caller's functions, waiting for the person to allow it. */
export interface ToolApprovalRequest {
  /** The call's id, which `decide` answers it by. */
  readonly id: string;
  /** The function the model wants run. */
  readonly name: string;
  /** The arguments as the model wrote them, a JSON object encoded as a string. */
  readonly arguments: string;
  /** The question the function asks. */
  readonly approval: ToolApproval;
  /**
   * The model's own words for why it wants the call, from the argument the approval names,
   * or the empty string.
   */
  readonly reason: string;
}

/** A person's answer to a call that asks first, for `Session.decide`. */
export interface ToolDecision {
  readonly allowed: boolean;
  /** What a declined call's step shows. */
  readonly summary?: string;
  /**
   * The call as the conversation shows it, for one this session was not asked on its own
   * socket: its function, its arguments as JSON, and the request and turn it is part of.
   */
  readonly call?: {
    readonly name: string;
    readonly arguments?: string;
    readonly requestId?: string;
    readonly turnId?: string;
    /** The person the step waits for, when it names one. Another person's call is left alone. */
    readonly targetUserId?: string;
  };
}

/** Somebody on the call, as the backend reports them. */
export interface Participant {
  readonly id: string;
  readonly userId: string;
  readonly name: string;
}

/**
 * One thing the conversation did.
 *
 * `kind` is the backend's own name for it: joined, hearing, heard, decision, responding,
 * response_delta, reasoning_delta, responded, said, blocked, speaking, spoke, turn, delegated,
 * task_settled, task_cancelled, tool_started, tool_updated, tool_ran, tool_held,
 * tool_call.started, tool_call.progress and tool_call.finished (each call's state, also kept in
 * `session.state`), tool_result_ignored, tool_approval_ignored, transferred, pressed,
 * looked_up, backchannel, interrupted, overlap_decided, conversation_compacted,
 * conversation_updated, models_changed, connector_unavailable, connector_scope_required,
 * command_stopped, error and left, and tool_call for a call waiting in the state's `approvals`. An event is told after `session.state` holds what its frame changed. The fields
 * below are filled from whichever of those carry them, and `frame` is the whole thing for
 * anything they do not cover.
 *
 * `speaking` is an utterance starting to be heard, and `text` is what the voice had been sent
 * for it by then; its `frame` has `turn_id`, `synthesis_id` and `at`. The utterance's `spoke`
 * follows with the same `synthesis_id`, its `characters` and `audio_duration_ms`, which is
 * how a page reveals a reply as it is said rather than as it is written. `session.speech`
 * does that sum, by turn, without a loop of its own.
 */
export interface SessionEvent {
  readonly kind: string;
  readonly text: string;
  readonly participant?: Participant;
  readonly interrupted: boolean;
  readonly pendingWork: boolean;
  readonly error: string;
  readonly frame: Frame;
}

export interface SessionOptions {
  /** The caller's own functions, which the model is offered and this process runs. */
  tools?: Tools;
  /** Also report what the caller is part way through saying, as `hearing` events. */
  interim?: boolean;
  /** Report the router's own routing decisions. On by default at the backend. */
  decisions?: boolean;
  /**
   * Whether to watch the conversation. On by default.
   *
   * A watched conversation is the lower-latency arrangement and the only one that reports
   * what the agent is doing word by word. A page on a hosted deployment can watch one too:
   * the socket carries the credential in its query, where the proxy reads it. Off, the
   * conversation is opened and read over HTTP instead — `responses.create()` asks,
   * `responses.items` reads the turn back — and `say`, `interrupt` and `events` have
   * nothing to send to.
   */
  watch?: boolean;
  /**
   * How the socket is dialled again when it drops, as it does when the network blinks or the
   * router is redeployed, or `false` to end the session with it. On by default.
   *
   * While it is away, the `connection` of `session.state` says so, and `events()`, the state and
   * the calls waiting for approval carry on. Once it is back the router sends what was missed. A
   * session whose socket could not come back within `windowMs` ends, and is carried on with
   * `sessions.attach(id)`, which `AgentChat` does by itself.
   */
  reconnect?: false | ReconnectOptions;
}

/**
 * How to carry a conversation on. The tools given are declared to the router in place of the
 * ones it was opened with, as on a fork.
 */
export interface AttachOptions extends SessionOptions {
  /**
   * How long the model waits for one of your tools, in milliseconds, in place of what the
   * conversation ran with. Left out, it keeps that, also after it ended. Zero is 30 seconds.
   */
  tool_timeout_ms?: number;
  /**
   * Whether to open the session's socket before returning it. True by default. False returns it
   * as soon as the router has read it, and `session.start()` opens the socket: a page can read
   * the conversation's channel meanwhile, rather than wait the few seconds the router takes to
   * carry on one that ended. Ignored with `watch: false`.
   */
  start?: boolean;
}

/** @deprecated `AttachOptions`, which both `sessions.attach` and `sessions.resume` take. */
export type ResumeOptions = AttachOptions;

/** What to change about a conversation while continuing it. */
export interface ForkOptions
  extends Omit<Schemas["ForkSessionRequest"], "model_overwrites">,
    SessionOptions {
  /**
   * What to change about the models, over whatever the parent was running. Server side only: a
   * device sending it is refused with a 403.
   */
  modelOverwrites?: Schemas["ModelOverwrites"];
}

/**
 * Stream Chat, as this session's transcript.
 *
 * Typed loosely on purpose. `stream-chat` is an optional peer dependency, so its types are
 * not here to import, and declaring them would mean keeping a copy in step with a package
 * this one does not depend on. A caller who has installed it gets the real types by naming
 * them: `(await session.chat()).channel as Channel`.
 */
export interface SessionChat {
  /** The connected `StreamChat` client. */
  client: ChatClient;
  /** The channel replies are written into. */
  channel: unknown;
}

/** Stream video, as the call this session is on. */
export interface SessionVideo {
  /** The connected `StreamVideoClient`. */
  client: VideoClient;
  /** The call the agent is in, ready to be joined. */
  call: unknown;
}

const sessionLogger = agentsLoggerSystem.getLogger("agents:session");

/**
 * One conversation, held in the acceleration backend.
 *
 * Nothing here does inference or touches media. The backend joins the call, hears the
 * caller, answers and speaks, and what arrives here are the events saying so. What stays
 * here is function calling, because the functions are here.
 */
export class Session {
  /**
   * Everything the session knows, as one value: the session as the router last described it,
   * where its socket is, the turns, their tool calls, the calls waiting for the person, what
   * the agent is doing and what it last reported going wrong. One frame off the socket is one
   * new value, so nobody sees part of what a frame changed without the rest. Follow a part of
   * it with `subscribeWithSelector`, or in React with `useStateStore` of the
   * `/react` entry.
   */
  readonly state: StateStore<SessionState>;
  /** This conversation's turns, and what each of them was made of. */
  readonly responses: Responses;
  /** Starts and stops the agent talking on the session's call. */
  readonly voice: Voice;
  /**
   * How much of each of the agent's replies has been heard on the call, by turn: what a
   * page reveals a reply's Chat message by, as it is said rather than as it is written.
   * `heard` moves with the clock, so a page animating a reply asks it each frame, and
   * `subscribe` says when it changed otherwise: a reply's voice started, was measured or cut
   * off, or a reply began or stopped being held for it. Where the voice last was, and whether a
   * reply is still to be said, are in `state`. Nothing is heard
   * for a conversation in writing, one not watched, or a router that does not send `speaking`.
   * While the agent is on the call, a reply known to be coming is held at nothing heard until
   * its voice starts, for up to `SPEECH_GRACE_MS`; voice stopped, here or by another process,
   * and the session ending stop that.
   */
  readonly speech: Pick<Speech, "heard" | "subscribe">;
  /** @internal What says the device lost and regained its network. Tests give their own. */
  network: Network = deviceNetwork;
  /** @internal The shortest healthcheck interval taken at the router's word. Tests lower it. */
  healthcheckFloorMs: number = HEALTHCHECK_INTERVAL_MS.min;
  /** @internal How long `close()` lets a question being asked again reach the router. Tests lower it. */
  askAgainCloseWaitMs: number = ASK_AGAIN_CLOSE_WAIT_MS;

  /**
   * Undefined for a conversation that is read and written to over HTTP rather than watched
   * (`watch: false`). Turns go in through `responses.create` and come back out of
   * `responses.items`.
   */
  private socket: Socket | undefined;
  /**
   * What `state` is made from. Everything that moves the state goes into it, and what acts,
   * such as `decide` or the next dial, reads it or the fields below, never the published value:
   * during what a socket that came back missed, that value is behind.
   */
  private readonly fold: SessionFold;
  /** What this device's camera showed lately, while something provides it: see `provideCameraFrames`. */
  private cameraFrames: CameraFrames | undefined;
  /** The clock `speech.heard` reads, fed every frame. What it says of the voice goes into `fold`. */
  private readonly speechClock: Speech;
  /** Above zero while several things are folded in that are to be published as one value. */
  private holding = 0;
  /** What a socket that came back missed, while it arrives: published once, when all of it is in. */
  private replay: Replay | undefined;
  /** Where the socket was dialled, and with what, for dialling it again. */
  private readonly socketPath: string;
  private readonly socketQuery: Record<string, string>;
  /** How a dropped socket is dialled again, or undefined when it is not. */
  private readonly redialing: Required<ReconnectOptions> | undefined;
  /** The last frame's cursor: a socket dialled again is sent what came after it. */
  private cursor = "";
  /** The request id of the last question asked, whose receipt a socket dialled again asks for. */
  private awaiting = "";
  /**
   * The last question asked through `responses`, as it was asked and when, which a socket that
   * came back may ask once more. Undefined once it has been, so it is asked again only once.
   */
  private question: { readonly text: string; readonly options: CreateResponseOptions & { requestId: string }; readonly at: number } | undefined;
  /** The question being asked again, which closing waits for a while, and what gives it up. */
  private askingAgain: { readonly done: Promise<void>; readonly stop: AbortController } | undefined;
  /** Dials in a row that did not get a lasting socket back, which the next wait grows with. */
  private attempts = 0;
  /**
   * When the first of drops in a row happened, none of whose sockets lasted: the window to give
   * up in is counted from it, so a link that takes the socket and drops it at once is not given
   * the whole window again on each.
   */
  private outage: number | undefined;
  /** Starts the waits, and the window, over once a socket has lasted. */
  private steady: ReturnType<typeof setTimeout> | undefined;
  /** Watches the socket carrying the conversation for going quiet, once it sends healthchecks. */
  private watchdog: Watchdog | undefined;
  /** Aborts once this side stops watching: every wait, dial and look-up of a reconnect with it. */
  private readonly unwatching = new AbortController();
  /** Cuts the wait before the next dial short, while there is one. */
  private hurry: (() => void) | undefined;
  /**
   * What was sent to answer each tool call, kept until the router says the call settled (finished,
   * ran or cancelled), and the socket it last went on. An answer written into a socket that was dropping is lost with it,
   * and the model would wait for it until the call times out: it goes again on the next socket.
   * The router takes one answer per call, so one that did arrive is ignored.
   */
  private readonly answers = new Map<string, { frames: Frame[]; sentOn: Socket | undefined }>();
  /**
   * The Stream Chat channel and the video call, each opened on first use, and the peers'
   * generation each was opened in: once the client lets its Stream clients go, they open again.
   */
  private chatPeer: Promise<SessionChat> | undefined;
  private chatPeerAt = 0;
  private videoPeerAt = 0;
  /**
   * @internal Who was signed in on the client when the session opened, or the empty string for
   * a client that named nobody, such as a backend's. Their signing out lets go of the session,
   * and a call waiting for the person is shown to them.
   */
  readonly openedAs: string;
  /**
   * Whether the session was on a call when it opened: a restart ends only such a call
   * (`restartEndedCall`). One moved onto a call since keeps the rules of one in writing, as on
   * Swift and Kotlin.
   */
  private readonly openedOnCall: boolean;
  /** How many requests about the session were asked, and which of them was last applied. */
  private askedAbout = 0;
  private describedFrom = 0;
  /**
   * How many requests about the session had been asked when the socket last said whether the
   * agent is on the call (`joined`'s `on_call`): an answer to one of those is older than that.
   */
  private onCallAsOf = 0;
  /** How many `joined` frames have said whether the agent is on the call. */
  private onCallFrames = 0;
  /** Stops hearing who is signed in. */
  private readonly unfollowUser: () => void;
  /** What the client tells who is signed in: held here, so it lives as long as the session. */
  private readonly userFollower = {
    followUser: (userId: string): void => {
      if (userId !== this.openedAs) {
        this.signOut();
      }
    },
  };
  /** The channel once it has opened, which a regenerate, an edit or an activation prunes. */
  private chatOpened: SessionChat | undefined;
  /** Channels shown from elsewhere, such as one an `AgentChat` was handed, pruned as the session's own is. */
  private readonly alsoPruned = new Set<unknown>();
  /** Stops following the channel's rewinds. */
  private unfollowRewinds: (() => void) | undefined;
  /** Gives the channel back the `stopAIResponse` Stream Chat gave it. */
  private detachStop: (() => void) | undefined;
  private videoPeer: Promise<SessionVideo> | undefined;
  private readonly client: Client;
  private readonly tools: Tools | undefined;
  /**
   * The functions `addTools` gave this session after it opened, by name, each in the `Tools` it
   * was added in; they run here before the session's own of the same name. `withdrawn` are the
   * names `removeTool` took from the session, which its own no longer run, and `unsettled` the
   * ones whose adding or withdrawing got no answer, or one that was neither a yes nor a refusal,
   * which the router may or may not offer.
   */
  private readonly added = new Map<string, Tools>();
  private readonly withdrawn = new Set<string>();
  private readonly unsettled = new Set<string>();
  /** The change of the session's tools under way, which the next one waits for. */
  private changing: Promise<void> = Promise.resolve();
  /** What arrived while nobody was reading, for the first reader to start with. */
  private readonly backlog: SessionEvent[] = [];
  private readonly readers = new Set<Reader>();
  /** What `on` registered, by the kind of event each wants. */
  private readonly handlers = new Map<string, Set<(event: SessionEvent) => void>>();
  private readonly running = new Map<string, AbortController>();
  private readonly holds = new Holds();
  /** Aborts when the socket ends, which stops even a call that asked to be held. */
  private readonly ending = new AbortController();
  private readonly asking = new Map<string, { request: ToolApprovalRequest; frame: Frame }>();
  /** The calls answered here, so answering one shown from the conversation again sends nothing. */
  private readonly answered = new Set<string>();
  /** Calls allowed from the conversation without their arguments, run once the router sends them. */
  private readonly allowedShown = new Set<string>();
  private readonly finished: Promise<void>;
  /**
   * For a session attached with `start: false`, until its socket opens: settles `finished` once
   * nothing will open it, and is what `start()` dials with.
   */
  private unstarted: { settle: (watched: Promise<void> | void) => void } | undefined;
  /** The `start()` under way, which a second call waits for rather than dialling again. */
  private starting: Promise<void> | undefined;
  /** What `start()` sends the resume POST with before it dials, for `attach` with tools. */
  private resume: Schemas["ResumeSessionRequest"] | undefined;
  /** That resume POST while it is under way, which a `close()` waits for before it stops. */
  private resuming: Promise<unknown> | undefined;
  /**
   * How this side let go of the session, which its socket ending then says: `detached`, by
   * `detach`, which ends nothing but this client's socket; `signed_out`, the person it was
   * opened as signed out; `closed`, by a `close` the router took, which ended it for everyone.
   * Whether it is over is its `connection`, in the fold.
   */
  private letGo: "detached" | "signed_out" | "closed" | undefined;
  /**
   * Whether the session is over here: its connection, as folded, will not come back. Read off
   * the working state rather than kept beside it. One never watched is over only once closed.
   */
  private get ended(): boolean {
    return !isLive(this.fold.state);
  }
  /** The stop under way, or done, which a second `close()` waits for rather than sending again. */
  private closing: Promise<void> | undefined;

  private constructor(
    client: Client,
    created: Schemas["Session"],
    // Its socket, how it is dialled to be opened later (`start: false`), or neither (`watch: false`).
    watched: (Dialling & { socket?: Socket }) | undefined,
    options: SessionOptions,
  ) {
    const socket = watched?.socket;
    this.client = client;
    this.socket = socket;
    this.socketPath = watched?.path ?? "";
    this.socketQuery = watched?.query ?? {};
    this.redialing = watched?.redialing;
    this.tools = options.tools;
    this.fold = new SessionFold({
      session: created,
      connection: socket ? { kind: "connected" } : { kind: "disconnected", reason: "unwatched" },
    });
    this.state = new StateStore<SessionState>(this.fold.state);
    const speech = new Speech({ voice: () => this.fold.state.isOnCall });
    this.speechClock = speech;
    this.speech = speech;
    speech.subscribe(() => this.apply({ type: "speech", speech: speech.get(), awaiting: speech.awaiting }));
    this.responses = new Responses(
      client,
      created.id,
      (asked, options) => {
        this.awaiting = options.requestId;
        this.question = { text: asked, options, at: Date.now() };
        const id = randomUUID();
        this.apply({ type: "said", id, text: asked });
        return () => this.apply({ type: "unsaid", id });
      },
      () => this.branching(),
    );
    this.openedOnCall = Boolean(created.call_id);
    this.voice = new Voice(
      client,
      created.id,
      () => this.describing(),
      (on) => this.onCallSettled(on),
      this.openedOnCall,
      () => this.fold.state.isOnCall,
    );
    this.openedAs = client.backend.userId;
    // Opened as nobody, as a local router allows, it is let go of once somebody signs in: they
    // do not inherit it. A backend never calls setUser, so its sessions are never let go of this
    // way. The client holds it weakly.
    this.unfollowUser = client.onUser(this.userFollower);
    if (socket) {
      this.finished = this.watch();
    } else if (watched) {
      this.finished = new Promise<void>((settle) => {
        this.unstarted = { settle };
      });
      // Let go of before it started, nothing will open it: `wait`, `close` and `detach` go on.
      this.unwatching.signal.addEventListener("abort", () => {
        if (!this.socket) {
          this.unstarted?.settle();
        }
      });
    } else {
      this.finished = Promise.resolve();
    }
  }

  /**
   * Creates the session and starts watching it.
   *
   * With `start_voice` it resolves once the backend is in the session's call, so a session
   * that has opened is one that is already listening. Without it the conversation is held
   * in writing.
   */
  static async open(
    client: Client,
    request: Schemas["CreateSessionRequest"],
    options: SessionOptions = {},
  ): Promise<Session> {
    const declared = options.tools?.declared() ?? [];
    const created = await client.post("/v1/agents/sessions", {
      body: declared.length > 0 ? { ...request, tools: declared } : request,
    });
    return Session.startWatching(client, created, options);
  }

  /** @internal Watches a newly created session, stopping it if watching fails. */
  static async startWatching(
    client: Client,
    created: Schemas["Session"],
    options: SessionOptions = {},
  ): Promise<Session> {
    try {
      return await Session.watching(client, created, options);
    } catch (cause) {
      // The session is live in the backend even though nothing here can watch it, so it is
      // stopped rather than left holding a call nobody is listening to.
      await client.post("/v1/agents/sessions/{id}/stop", { path: { id: created.id } })
        .catch(() => undefined);
      throw cause;
    }
  }

  /**
   * Starts watching a session the router has already created.
   *
   * Separate from `open` because a fork is created by a different request and is otherwise
   * the same thing afterwards: one socket, one tool runner, one way of being closed.
   */
  static async watching(
    client: Client,
    created: Schemas["Session"],
    options: SessionOptions = {},
  ): Promise<Session> {
    // A conversation nothing is watching. The turns are the whole of what a caller here
    // does with it, and asking for a socket first would mean a page could not have one:
    // the proxy refuses the only socket a browser is able to open.
    if (options.watch === false) {
      return new Session(client, created, undefined, options);
    }

    // Checked before dialling, so a mistake in them leaves no socket open.
    const how = dialling(created.id, options);
    const socket = await dial(client, how);
    return new Session(client, created, { ...how, socket }, options);
  }

  /**
   * @internal A session the router has, returned before its socket is dialled: `start()` opens
   * it. For `sessions.attach(id, { start: false })`.
   */
  static unstarted(
    client: Client,
    created: Schemas["Session"],
    options: SessionOptions = {},
    resume?: Schemas["ResumeSessionRequest"],
  ): Session {
    if (options.watch === false) {
      return new Session(client, created, undefined, options);
    }
    const session = new Session(client, created, dialling(created.id, options), options);
    session.resume = resume;
    return session;
  }

  /**
   * Opens the socket of a session attached with `start: false`, and resolves once it is open.
   * Tools or a `tool_timeout_ms` given to `attach` are sent first, which carries the conversation
   * on. Meanwhile `chat()` and `responses` work, so a page can show the conversation while the
   * router carries it on, which for one that ended takes a few seconds.
   *
   * If it cannot be opened, the promise rejects, and `state.connection` stays `disconnected`
   * with the reason `unwatched` and the error as its `cause`; calling `start()` again tries
   * again. A session already watching resolves at once. One opened with `watch: false` has no
   * socket to open and throws a `ConfigurationError`, and one that was closed, detached or let
   * go of on a sign-out rejects with a `SocketClosedError`.
   */
  start(): Promise<void> {
    if (this.socket) {
      return Promise.resolve();
    }
    if (!this.unstarted) {
      throw new ConfigurationError(
        "this conversation was opened with watch: false, so it has no socket to start: attach " +
          "it without watch: false",
      );
    }
    if (!this.starting) {
      const starting = this.dialFirst();
      this.starting = starting;
      starting.catch(() => {
        if (this.starting === starting) {
          this.starting = undefined;
        }
      });
    }
    return this.starting;
  }

  private async dialFirst(): Promise<void> {
    const unstarted = this.unstarted;
    if (!unstarted || this.unwatching.signal.aborted || this.ended) {
      throw new SocketClosedError("the session was let go of before its socket opened");
    }
    this.apply({ type: "connection", connection: { kind: "connecting" } });
    let socket: Socket;
    try {
      const resume = this.resume;
      if (resume) {
        const resuming = this.client.post("/v1/agents/sessions/{id}/resume", {
          path: { id: this.id },
          body: resume,
          signal: this.unwatching.signal,
        });
        this.resuming = resuming;
        let resumed: Schemas["Session"];
        try {
          resumed = await resuming;
        } finally {
          this.resuming = undefined;
        }
        // Taken once: a dial that fails after it is tried again without carrying it on twice.
        this.resume = undefined;
        if (!this.unwatching.signal.aborted && !this.ended) {
          this.described(resumed);
        }
      }
      socket = await dial(
        this.client,
        { path: this.socketPath, query: this.socketQuery, redialing: this.redialing },
        this.unwatching.signal,
      );
    } catch (cause) {
      const error = cause instanceof Error ? cause : new Error(String(cause));
      if (!this.unwatching.signal.aborted && !this.ended) {
        this.apply({ type: "connection", connection: { kind: "disconnected", reason: "unwatched", cause: error } });
      }
      throw this.unwatching.signal.aborted
        ? new SocketClosedError("the session was let go of before its socket opened")
        : error;
    }
    if (this.unwatching.signal.aborted || this.ended) {
      socket.close();
      throw new SocketClosedError("the session was let go of before its socket opened");
    }
    this.socket = socket;
    this.unstarted = undefined;
    this.apply({ type: "connection", connection: { kind: "connected" } });
    unstarted.settle(this.watch());
  }

  /** The backend's id for the session. */
  get id(): string {
    return this.fold.state.session.id;
  }

  /** Where this session's lines are logged: the `agents:session` scope, tagged with its id. */
  private get log(): ScopedLogger {
    return sessionLogger.withExtraTags(this.id);
  }

  /** The conversation replies are written into, typed or spoken. Empty for an incognito session. */
  get conversationId(): string {
    return this.fold.state.session.conversation_id ?? "";
  }

  /**
   * Answers a call waiting in the state's `approvals`, or one the conversation shows waiting.
   *
   * Allowed, the function runs and its result goes back as it would have. Declined, it never
   * runs: the model is told the person declined, and the call's step shows `summary`.
   *
   * A call this session was not asked on its own socket, such as one shown from the channel
   * after `sessions.attach` or a restart, is answered when `call` says what the conversation
   * shows of it, which `AgentChat.decide` reads for you: an allowed call of one of this
   * session's tools then runs here. Without `call`, such a call is left alone, so answering
   * twice does nothing; the router ignores an answer that reaches no waiting call. If the answer
   * cannot be sent, the call goes on waiting. A call the conversation shows waiting for somebody
   * other than the user signed in here throws `ToolCallNotYoursError`: it is theirs to answer.
   */
  decide(id: string, answer: ToolDecision): void {
    const waiting = this.asking.get(id);
    if (!waiting) {
      if (answer.call) {
        this.decideShown(id, answer.call, answer);
      }
      return;
    }
    const ids: Record<string, string> = {};
    for (const key of ["request_id", "turn_id"]) {
      if (text(waiting.frame, key)) {
        ids[key] = text(waiting.frame, key);
      }
    }
    this.answer({
      type: "tool_approval",
      tool_call_id: id,
      allowed: answer.allowed,
      ...(answer.summary ? { summary: answer.summary } : {}),
      ...ids,
    });
    this.asking.delete(id);
    this.answered.add(id);
    this.approvalsChanged();
    if (answer.allowed) {
      void this.runTool(waiting.frame);
    } else {
      this.answer({
        type: "tool_result",
        tool_call_id: id,
        ...ids,
        error: "The person declined this call.",
      });
    }
  }

  /**
   * Answers a call that never reached this socket, from what the conversation shows of it, once.
   * The router settles a client call only with its result, so a declined one is answered with
   * the same error a waiting one gets, and an allowed one of this session's tools is run here.
   * One whose arguments the conversation left out runs when the router sends the call, which it
   * does to a session that attaches while the call waits.
   */
  private decideShown(id: string, call: NonNullable<ToolDecision["call"]>, { allowed, summary }: ToolDecision): void {
    if (this.answered.has(id)) {
      return;
    }
    // A call the step says waits for somebody else is theirs to answer, not this client's.
    const me = this.client.backend.userId;
    if (call.targetUserId && me && call.targetUserId !== me) {
      throw new ToolCallNotYoursError(id, call.targetUserId);
    }
    const ids = {
      ...(call.requestId ? { request_id: call.requestId } : {}),
      ...(call.turnId ? { turn_id: call.turnId } : {}),
    };
    this.answer({ type: "tool_approval", tool_call_id: id, allowed, ...(summary ? { summary } : {}), ...ids });
    this.answered.add(id);
    if (!allowed) {
      this.answer({ type: "tool_result", tool_call_id: id, ...ids, error: "The person declined this call." });
    } else if (this.functionsFor(call.name)?.has(call.name)) {
      if (call.arguments === undefined) {
        this.allowedShown.add(id);
      } else {
        void this.runTool({ type: "tool_call", id, name: call.name, arguments: call.arguments, ...ids });
      }
    }
  }

  /**
   * @internal Whether the call `id` waits for the person on this session's socket, as it is now:
   * not the published `approvals`, which lag behind while a socket that came back catches up.
   */
  asks(id: string): boolean {
    return this.asking.has(id);
  }

  /**
   * Declines the sign-in a call of one of the agent's connectors waits for, whose step in the
   * conversation is `awaiting_authorization`: the person's Not now. The router answers the call
   * itself, so it runs nothing and the agent is told the person did not connect. A call that
   * is not waiting is left alone.
   */
  declineLogin(toolCallId: string): void {
    this.answer({ type: "tool_approval", tool_call_id: toolCallId, allowed: false });
  }

  /**
   * Yields what the backend did until the conversation ends.
   *
   * Each loop over it is told everything from when it started reading, so a caption view and a
   * latency panel can each have one. The first loop also gets what arrived while nobody was
   * reading. A loop that falls 256 events behind throws an `EventsOverrunError` once it has
   * read what it holds, rather than going on with a hole or ending as though the conversation
   * had: the session still answers its tool calls, and its stores still hold what was said.
   */
  async *events(): AsyncGenerator<SessionEvent> {
    const reader: Reader = {
      queue: this.readers.size === 0 ? this.backlog.splice(0) : [],
      wake: undefined,
      behind: false,
      room: 0,
    };
    this.readers.add(reader);
    try {
      while (true) {
        const next = reader.queue.shift();
        if (next !== undefined && reader.room > 0) {
          reader.room -= 1;
        }
        if (next !== undefined) {
          yield next;
          continue;
        }
        if (reader.behind) {
          throw new EventsOverrunError(BUFFERED_EVENTS);
        }
        if (this.ended) {
          return;
        }
        await new Promise<void>((resolve) => {
          reader.wake = resolve;
        });
        reader.wake = undefined;
      }
    } finally {
      this.readers.delete(reader);
    }
  }

  /**
   * Calls `handler` with every event of `kind` that `events()` yields, such as
   * `tool_call.finished` or `responded`, from now until the returned function is called. It
   * needs no loop over `events()` and takes nothing from one. `session.state` already holds
   * what the event's frame changed when `handler` is called.
   */
  on(kind: string, handler: (event: SessionEvent) => void): () => void {
    let handlers = this.handlers.get(kind);
    if (handlers === undefined) {
      handlers = new Set();
      this.handlers.set(kind, handlers);
    }
    const added = handlers;
    const handle = (event: SessionEvent): void => handler(event);
    added.add(handle);
    return () => {
      added.delete(handle);
    };
  }

  /**
   * Answers the router's `get_video_frames` from `frames`, what this device's camera showed
   * lately, until the returned function is called. A `VoiceSession` does this while its camera
   * is on; it is here for a page that films some other way. The last to provide is the one
   * asked, and letting go of an earlier one changes nothing.
   */
  provideCameraFrames(frames: CameraFrames): () => void {
    this.cameraFrames = frames;
    return () => {
      if (this.cameraFrames === frames) {
        this.cameraFrames = undefined;
      }
    };
  }

  /**
   * Speaks text without going through the model, for when you know what should be said.
   * Server side only: the router refuses words a device puts in the agent's mouth, so a client
   * without the API secret throws a `ConfigurationError` at once. Sent over HTTP while the
   * socket is coming back or has gone quiet, and the promise says whether that went. A session
   * that is not watched, or has ended, throws at once, as it always did.
   */
  say(said: string, options: { interrupt?: boolean } = {}): Promise<void> {
    if (!this.client.backend.serverSide) {
      throw new ConfigurationError(
        "say is server side only: the router does not let a device put words in the agent's " +
          "mouth, so ask with responses.create() from here, or say it from your backend",
      );
    }
    const socket = this.held();
    if (this.writable(socket)) {
      if (options.interrupt) {
        socket.send({ type: "interrupt" });
      }
      socket.send({ type: "say", text: said });
      return Promise.resolve();
    }
    if (!socket.open) {
      this.comingBack(socket);
    }
    // The socket is coming back, or went quiet: the same commands go over HTTP meanwhile.
    return (async () => {
      if (options.interrupt) {
        await this.client.post("/v1/agents/sessions/{id}/interrupt", { path: { id: this.id } });
      }
      await this.client.post("/v1/agents/sessions/{id}/say", { path: { id: this.id }, body: { text: said } });
    })();
  }

  /**
   * Abandons the reply being spoken, or with `requestId` the one answering that request. Sent
   * over HTTP while the socket is coming back or has gone quiet, so a stop button works through a drop, and the
   * promise says whether that went. A session that is not watched, or has ended, throws at once,
   * as it always did.
   */
  interrupt(options: { requestId?: string } = {}): Promise<void> {
    const socket = this.held();
    if (this.writable(socket)) {
      socket.send({
        type: "interrupt",
        ...(options.requestId ? { request_id: options.requestId } : {}),
      });
      return Promise.resolve();
    }
    if (!socket.open) {
      this.comingBack(socket);
    }
    if (options.requestId) {
      return this.client
        .post("/v1/agents/sessions/{id}/commands/{request_id}/interrupt", {
          path: { id: this.id, request_id: options.requestId },
        })
        .then(() => undefined);
    }
    return this.client.post("/v1/agents/sessions/{id}/interrupt", { path: { id: this.id } }).then(() => undefined);
  }

  /**
   * Dials the socket now rather than once the wait before the next try is out: a Retry button's,
   * while the state's `connection` is `reconnecting`. Does nothing otherwise. A session whose socket is
   * `disconnected` is over here, and is carried on with `sessions.attach(id)`.
   */
  reconnect(): void {
    this.hurry?.();
  }

  /**
   * Changes this session alone: its title, description, custom labels, whether it is pinned,
   * its models or its voice.
   *
   * A person's device may change the title, description and custom labels and pin or unpin
   * the session; the models and the voice are server side only. The agent config it started
   * from is untouched and a field left out is left as it is. A session that ended can still be
   * renamed, relabelled and pinned; the rest needs it running and takes over from its next
   * turn, so a reply being spoken finishes on what it started with. A target that does not
   * route is refused and the conversation carries on. The state's `session` is what the router
   * answered.
   */
  async update(changes: Schemas["UpdateSessionRequest"]): Promise<Schemas["Session"]> {
    const answered = this.describing();
    const updated = await this.client.patch("/v1/agents/sessions/{id}", {
      path: { id: this.id },
      body: changes,
    });
    answered(updated);
    return updated;
  }

  /**
   * Pins this conversation, which a query sorted by `pinned` lists first, and answers it with
   * its `pinned_at`. It moves nothing else. See `sessions.pin`.
   */
  pin(): Promise<Schemas["Session"]> {
    return this.update({ pinned: true });
  }

  /** Unpins this conversation, and answers it without a `pinned_at`. */
  unpin(): Promise<Schemas["Session"]> {
    return this.update({ pinned: false });
  }

  /**
   * Gives the agent more of your functions while the conversation runs, such as the ones a card
   * shown in it brings, for this session alone. Their calls are run here, as those of the tools
   * it was opened with are.
   *
   * The router waits for the reply in progress, and every call in flight, to finish, and the
   * model is offered them from the next turn: so do not wait for this from inside one of this
   * session's functions, which it would be waiting for. A name the session already has is
   * refused with a 409: to change a function, `removeTool` it first, so that no call runs half
   * under each. A name the router holds that this session did not add, as one a session of this
   * conversation added before a page reloaded, is taken over: withdrawn and added again. Only
   * the kind of caller that opened the session may (a device its own, a backend a backend's),
   * and a name the session offers from elsewhere, such as a connector's, is a 409.
   * Refused with a 4xx, the router offers none of them and none is run here. When the answer is
   * lost, or is any other failure, such as a 502 from a gateway in front of a router that had
   * added them, the functions go on being run here, and adding one of their names again
   * withdraws it first.
   */
  async addTools(more: Tools): Promise<void> {
    // A conversation nothing is watching has nowhere to be asked for a call.
    this.held();
    await this.oneAtATime(async () => {
      const declared = more.declared();
      // A name whose last change was never settled may or may not be the router's: it is
      // withdrawn first, so the router and this session agree on which function it is.
      for (const { name } of declared) {
        if (this.unsettled.has(name)) {
          await this.withdraw(name, true);
        }
      }
      // Run from before the router answers: the next turn can call one before the answer is
      // here. A name already run here keeps its function, since the router refuses to add it
      // again.
      const fresh = declared
        .map(({ name }) => name)
        .filter((name) => !this.added.has(name) && (this.withdrawn.has(name) || !this.tools?.has(name)));
      const post = (tools: typeof declared, names: readonly string[]) => {
        for (const name of names) {
          this.added.set(name, more);
        }
        return this.client.post("/v1/agents/sessions/{id}/tools", {
          path: { id: this.id },
          body: { tools },
        });
      };
      // Names this took over and gave back after the batch was refused, which it now runs.
      const kept = new Set<string>();
      try {
        try {
          await post(declared, fresh);
        } catch (cause) {
          // The router holds a name this session never added: one an earlier session of the same
          // caller on this conversation added and never gave back, as a page reloaded with a
          // card open does. Its calls would go to a session that no longer runs it, so it is
          // taken over: withdrawn and added once more. A name only the caller can withdraw: one
          // the session offers from elsewhere, such as a connector's, stays, and is still a 409.
          if (!(cause instanceof RouterError && cause.status === 409) || fresh.length === 0) {
            throw cause;
          }
          const withdrawn: string[] = [];
          for (const name of fresh) {
            if (await this.withdrawIfHeld(name)) {
              withdrawn.push(name);
            }
          }
          try {
            await post(declared, fresh);
          } catch (again) {
            // Refused still, for a name that is not the caller's: what was withdrawn for it is
            // given back, so a refused batch leaves the conversation the tools it had. They are
            // run here from now on.
            if (withdrawn.length > 0) {
              try {
                await post(
                  declared.filter(({ name }) => withdrawn.includes(name)),
                  withdrawn,
                );
                withdrawn.forEach((name) => kept.add(name));
              } catch {
                withdrawn.forEach((name) => this.unsettled.add(name));
              }
            }
            throw again;
          }
        }
      } catch (cause) {
        // Refused, the router offers none of them. Otherwise it may have added them, so their
        // calls are still run here until a later change of the name settles it.
        for (const name of fresh.filter((each) => !kept.has(each))) {
          if (refusal(cause)) {
            this.added.delete(name);
          } else {
            this.unsettled.add(name);
          }
        }
        throw cause;
      }
    });
  }

  /**
   * Withdraws one of your functions, whether the session was opened with it or it was added
   * since. The router waits as it does for `addTools`, so once this resolves no call of it is in
   * flight and none can be made, and it is no longer run here; do not wait for this from inside
   * one of this session's functions either. A name you have no tool by is a 404, and refused
   * with a 4xx, nothing changes. When the answer is lost, or is any other failure, such as a 502
   * from a gateway in front of a router that had withdrawn it, the function goes on being run
   * here, and removing or adding the name again withdraws it first, a 404 then being as good.
   */
  removeTool(name: string): Promise<void> {
    return this.oneAtATime(() => this.withdraw(name, this.unsettled.has(name)));
  }

  /**
   * The socket, or what to do instead of it.
   *
   * Everything reached through here is a message to a conversation being watched, and a
   * conversation opened with `watch: false` is not being watched by anything. Saying so, and
   * saying what does work, beats a property read on undefined: this is the difference
   * between a page and a server, and it is the first thing a caller writing a page hits.
   */
  private held(): Socket {
    if (!this.socket && this.unstarted && !this.ended) {
      throw new ConfigurationError(
        "this conversation's socket has not been started: call start() first, or use " +
          "responses.create() meanwhile",
      );
    }
    if (!this.socket) {
      throw new ConfigurationError(
        "this conversation is not being watched, so there is nothing to send to: open it " +
          "without watch: false, or use responses.create() and read the turn back through " +
          "responses.items",
      );
    }
    return this.socket;
  }

  /**
   * Continues this conversation as a new one.
   *
   * What a fork is for is asking the same question differently: from here on with a harder
   * model, or of a different agent, or down a branch you want to keep separately from the one
   * you already have. The parent is untouched and keeps its own transcript.
   *
   * The history comes across by default. The fork writes into a channel of its own, so the
   * two do not end up interleaved in one transcript with no way to tell which turn belonged
   * to which. An incognito parent cannot be forked, because there is nothing to fork from.
   *
   * The router gives the fork the tools this session offers when it forks, those `addTools`
   * added included and those `removeTool` withdrew left out, and the fork runs the functions
   * this session runs for them as its own, unless given `tools`, and a name whose change was
   * never settled here is unsettled in the fork too. A change of them under way is finished
   * first, so do not wait for this from inside one of this session's functions, which it would
   * be waiting for.
   */
  async fork(options: ForkOptions = {}): Promise<Session> {
    const { tools, interim, decisions, watch, reconnect, modelOverwrites, ...rest } = options;
    // The fork inherits the parent's tools unless it was given its own: the functions are
    // here in this process, and a conversation continued without them would offer the model
    // tools it cannot run. They are read, and the fork asked for, between changes of them, so
    // the fork runs the ones the router copied.
    const [forked, inherited, unsettled] = await this.oneAtATime(async () => {
      const inherited = tools ?? this.current();
      const unsettled = new Set(this.unsettled);
      const forked = await this.client.post("/v1/agents/sessions/{id}/fork", {
        path: { id: this.id },
        body: {
          ...rest,
          ...(modelOverwrites ? { model_overwrites: modelOverwrites } : {}),
        },
      });
      return [forked, inherited, unsettled] as const;
    });
    const fork = await Session.startWatching(this.client, forked, {
      tools: inherited,
      ...(interim === undefined ? {} : { interim }),
      ...(decisions === undefined ? {} : { decisions }),
      // Dialled again as this session is, unless told otherwise. One nothing watched has no
      // way of its own, so the fork takes the default.
      ...(reconnect !== undefined ? { reconnect } : this.socket ? { reconnect: this.redialing ?? false } : {}),
      // A fork of a conversation nothing is watching is not watched either, unless the
      // caller says otherwise: whatever stopped the parent holding a socket still holds.
      watch: watch ?? Boolean(this.socket),
    });
    // The router copied whatever it offers by those names, which this session never learned,
    // so the fork's next change of one withdraws it first.
    for (const name of unsettled) {
      fork.unsettled.add(name);
    }
    return fork;
  }

  /**
   * The Stream Chat channel this conversation is written into.
   *
   * `stream-chat` is an optional peer dependency, opted into by importing
   * `@stream-io/stream-agents/chat` once, so a caller who never touches chat installs nothing
   * and ships nothing. A caller who forgot the import is told which one.
   *
   * It opens on the `StreamChat` handed over with `client.use`, or else on one connected as
   * the user `setUser` named, with the Stream key the client was given, which every session
   * of this client shares.
   *
   * Until the session is closed, the channel's `stopAIResponse`, which the default stop button
   * of Stream Chat's composers calls, also interrupts the reply, as `interrupt()` does.
   */
  chat(): Promise<SessionChat> {
    if (this.notTheirs()) {
      return Promise.reject(this.noLongerTheirs());
    }
    const { generation } = this.client.peers;
    if (!this.chatPeer || this.chatPeerAt !== generation) {
      const opening = this.openChat();
      this.chatPeer = opening;
      this.chatPeerAt = generation;
      // A failure is not kept: the next call tries again, since what failed may have been the
      // network, or a `setUser` that had not happened yet.
      opening.catch(() => {
        if (this.chatPeer === opening) {
          this.chatPeer = undefined;
        }
      });
    }
    return this.chatPeer;
  }

  /**
   * The Stream video call the agent is on, `agent:<session id>`.
   *
   * The same arrangement as chat: `@stream-io/video-client` is an optional peer dependency,
   * opted into by importing `@stream-io/stream-agents/video` once, and the client handed over
   * with `client.use` is used when there is one. A session held in writing has no call, and
   * asking for one says so.
   */
  video(): Promise<SessionVideo> {
    if (this.notTheirs()) {
      return Promise.reject(this.noLongerTheirs());
    }
    const { generation } = this.client.peers;
    if (!this.videoPeer || this.videoPeerAt !== generation) {
      const opening = this.openVideo();
      this.videoPeer = opening;
      this.videoPeerAt = generation;
      // Not kept when it fails, for the same reason as chat's, and so a failed join can be tried again.
      opening.catch(() => {
        if (this.videoPeer === opening) {
          this.videoPeer = undefined;
        }
      });
    }
    return this.videoPeer;
  }

  /** Resolves when the conversation ends. */
  async wait(): Promise<void> {
    await this.finished;
  }

  /**
   * Deletes what this conversation remembered. Ending it keeps its memories, so the next
   * conversation knows what this one established; this is how to take them back. Server
   * side only.
   */
  deleteMemories(): Promise<void> {
    return this.client.delete("/v1/agents/sessions/{id}/memories", { path: { id: this.id } });
  }

  /**
   * Deletes this conversation: it is stopped, and its turns and what it remembered are
   * deleted with it. See `sessions.delete`.
   */
  delete(): Promise<void> {
    return this.client.delete("/v1/agents/sessions/{id}", { path: { id: this.id } });
  }

  /**
   * Stops watching the conversation without ending it: this client lets go, and the session
   * goes on for every other page, device or watcher of it, which `close` would end it for.
   * What a page leaving a conversation does, such as a chat screen unmounting.
   *
   * A conversation kept in Stream Chat that nobody watches any more is ended by the router a
   * few minutes later, keeping what it recorded, so letting go is not leaving it running for
   * ever; one opened again in that time carries on where it was. A call is the exception: the
   * router keeps it going while voice is on, so stop voice, or `close`, to end it. Safe to call
   * twice.
   */
  async detach(): Promise<void> {
    this.letGo ??= "detached";
    // Stops the dialling too: a socket that is away must not come back after the page let go.
    this.unwatching.abort();
    this.unfollowRewinds?.();
    this.unfollowRewinds = undefined;
    this.detachStop?.();
    this.detachStop = undefined;
    if (this.socket && !this.ended) {
      this.log.info(`letting the socket go, as ${this.letGo}`);
    }
    this.socket?.close();
    await this.finished.catch(() => undefined);
    // One never watched has no socket whose end says so, and nothing else lets go of it.
    if (!this.socket && !this.ended) {
      this.end({ kind: "disconnected", reason: "closed" });
    }
  }

  /**
   * The person the session was opened as signed out, or another signed in: this client lets go
   * of their conversation, as `detach` does, and no longer hands out their channel or call.
   */
  private signOut(): void {
    if (this.letGo || this.ended) {
      return;
    }
    this.letGo = "signed_out";
    this.unwatching.abort();
    this.unfollowRewinds?.();
    this.unfollowRewinds = undefined;
    this.detachStop?.();
    this.detachStop = undefined;
    if (this.socket) {
      this.log.info("letting the socket go, as signed_out");
      // The read loop ends with the socket, and says why.
      this.socket.close();
    } else {
      this.end({ kind: "disconnected", reason: "signed_out" });
    }
  }

  /**
   * Whether the person this session was opened as is no longer the one signed in: read from the
   * client itself, so a session that ended or was let go of before they signed out is not
   * handed to whoever is signed in now.
   */
  private notTheirs(): boolean {
    return this.letGo === "signed_out" || (this.openedAs !== "" && this.client.backend.userId !== this.openedAs);
  }

  private noLongerTheirs(): ConfigurationError {
    if (this.openedAs === "") {
      return new ConfigurationError(
        "this session was opened before anybody signed in, so it is nobody's to carry on: open " +
          "the conversation again as whoever is signed in now",
      );
    }
    return new ConfigurationError(
      `this session was opened as ${this.openedAs}, who has since signed out: carry the ` +
        "conversation on with sessions.attach(id) as whoever is signed in now",
    );
  }

  /**
   * @internal
   * @deprecated `detach`, which this was called before it was public.
   */
  stopWatching(): Promise<void> {
    return this.detach();
  }

  /**
   * Ends the conversation, for everyone watching it, not only this client: `detach` is how to
   * let go of it without ending it. Safe to call after it has already ended, and while it is
   * being stopped: a second call waits for the first rather than stopping it again. Everything
   * it recorded and remembered is kept; `delete` is what takes those away.
   */
  close(): Promise<void> {
    if (!this.closing) {
      const closing = this.shut();
      this.closing = closing;
      // A failure is not kept: the conversation may still be going, and the next call tries again.
      closing.catch(() => {
        if (this.closing === closing) {
          this.closing = undefined;
        }
      });
    }
    return this.closing;
  }

  private async shut(): Promise<void> {
    if (this.letGo === "closed") {
      return;
    }
    // A question being asked again would otherwise reach the router after the stop, and carry
    // on the conversation that was just ended.
    await this.letAskingAgainLand();
    // A resume under way carries the conversation on once it lands: a stop sent before it would
    // find nothing running, be taken as closed, and leave it going with nobody watching.
    await this.resuming?.catch(() => undefined);
    // A socket that went quiet may be gone without a word, and a close written into it would
    // never arrive: the router is told over HTTP instead.
    if (this.socket && this.writable(this.socket)) {
      this.socket.send({ type: "close" });
    } else {
      try {
        await this.client.post("/v1/agents/sessions/{id}/stop", { path: { id: this.id } });
      } catch (cause) {
        // A router that is not updated sends session_not_found for a session that does not exist.
        const gone = cause instanceof RouterError && cause.status === 404 &&
          (cause.code === "not_found" || cause.code === "session_not_found");
        if (!gone) {
          // The conversation may still be going, and closing again asks again. But a session
          // told to close stops watching now: one whose socket is away would otherwise keep
          // dialling, and come back, after the app was done with it. Its socket then says this
          // client let go, not that the conversation ended.
          // One attached with `start: false` that has not started is let go of the same way:
          // `wait()` settles with it detached, rather than while it still reads as live.
          const unstarted = !this.socket && this.unstarted !== undefined;
          if (this.socket || unstarted) {
            this.letGo ??= "detached";
          }
          this.unwatching.abort();
          if (unstarted && !this.ended) {
            this.end({ kind: "disconnected", reason: "closed" });
          }
          throw cause;
        }
      }
    }
    this.letGo = "closed";
    this.unwatching.abort();
    this.unfollowRewinds?.();
    this.unfollowRewinds = undefined;
    this.detachStop?.();
    this.detachStop = undefined;
    this.socket?.close();
    await this.finished;
    // One nothing watched, or that this client had let go of, has no socket left to say so.
    const { connection } = this.fold.state;
    const letGo =
      connection.kind === "disconnected" && (connection.reason === "detached" || connection.reason === "signed_out");
    if (!this.socket || letGo) {
      this.end({ kind: "disconnected", reason: "closed" });
    }
  }

  /**
   * Reads the socket until the conversation ends, answering the model's tool calls as they
   * arrive and handing everything else to whoever is reading events.
   *
   * It runs whether or not anybody is reading, because a tool call the model is waiting on
   * cannot depend on the caller having started a loop. A socket that drops rather than closes
   * is dialled again after the last frame read, and reading carries on from the new one.
   */
  private async watch(): Promise<void> {
    let ended: Disconnected = { kind: "disconnected", reason: "ended" };
    try {
      let socket = this.held();
      let resumed = false;
      while (true) {
        this.connected(socket, resumed);
        // A socket that went quiet for several healthchecks is dropped, and dialled again like any
        // other that dropped. Watched from its own first healthcheck, not its open: a node from
        // before healthchecks sends none, and a quiet conversation on it is no dead socket.
        const watchdog = new Watchdog((silentForMs) => socket.drop(new SocketSilentError(silentForMs)));
        this.watchdog = watchdog;
        try {
          await this.read(socket, resumed, watchdog);
        } finally {
          watchdog.stop();
        }
        clearTimeout(this.steady);
        const dropped = socket.closedBy;
        if (this.unwatching.signal.aborted || this.letGo === "closed") {
          ended = { kind: "disconnected", reason: "closed" };
          break;
        }
        // Closed by the router on purpose, which is how it says the conversation is over. So is a
        // call it took off on its way down (1012): neither keeps the drop as a failure, so a call
        // on this device is left rather than kept for a socket that may come back.
        if (!dropped || !this.redials(socket)) {
          ended = { kind: "disconnected", reason: "ended", ...(dropped && !this.restartEndedCall(socket) ? { cause: dropped } : {}) };
          break;
        }
        // A close the router sent says why in its own words. A failure has only the transport's
        // message, which can name the router's URL, so it goes as its name alone.
        this.log.info(`socket dropped: ${dropped.code !== undefined ? dropped.message : described(dropped)}`);
        const next = await this.redial(dropped);
        if (!(next instanceof Socket)) {
          ended = next;
          break;
        }
        socket = next;
        this.socket = socket;
        resumed = true;
      }
    } catch (cause) {
      ended = { kind: "disconnected", reason: "ended", cause: cause instanceof Error ? cause : new Error(String(cause)) };
      throw cause;
    } finally {
      this.end(ended);
    }
  }

  /** Marks `socket` as the one carrying the conversation, and sends it what is still unanswered. */
  private connected(socket: Socket, resumed: boolean): void {
    if (resumed) {
      this.apply({ type: "connection", connection: { kind: "connected" } });
      for (const kept of this.answers.values()) {
        this.sendAnswers(kept, socket);
      }
    }
    // A socket that lasts starts the waits over; one that drops at once carries them on, so a
    // link that accepts and drops is not dialled twice a second.
    clearTimeout(this.steady);
    if (this.redialing) {
      this.steady = setTimeout(() => {
        this.attempts = 0;
        this.outage = undefined;
      }, this.redialing.steadyMs);
      (this.steady as { unref?: () => void }).unref?.();
    }
  }

  /**
   * Dials the socket again, waiting longer between each try, until it opens, this side stops
   * watching, the router says the conversation is gone or refuses it, or the window runs out.
   * Returns the socket, or where the connection ended up instead.
   */
  private async redial(dropped: Error): Promise<Socket | Disconnected> {
    const { windowMs, baseDelayMs, maxDelayMs, dialTimeoutMs } = this.redialing ?? RECONNECT_DEFAULTS;
    const stopping = this.unwatching.signal;
    this.outage ??= Date.now();
    const since = this.outage;
    const deadline = since + windowMs;
    let cause = dropped;
    // Woken by the network coming back or by `reconnect()`: dial at once rather than wait.
    let now = false;
    while (!stopping.aborted) {
      if (Date.now() >= deadline) {
        this.log.warn(`stopped reconnecting, no attempt got through within ${windowMs} ms (${described(cause)})`);
        return { kind: "disconnected", reason: "gave_up", cause };
      }
      const hurried = new AbortController();
      this.hurry = () => hurried.abort();
      const stopWatchingNetwork = this.network.watch(this.hurry);
      const until = anySignal([stopping, hurried.signal]);
      try {
        if (this.network.offline()) {
          // Nothing to dial while the device has no network: wait for it.
          this.log.debug("reconnect held until the network is back");
          this.apply({ type: "connection", connection: { kind: "offline", since, cause } });
          await wait(deadline - Date.now(), until);
          now = hurried.signal.aborted;
          continue;
        }
        this.attempts += 1;
        const delay = now ? 0 : Math.min(reconnectDelay(this.attempts, baseDelayMs, maxDelayMs), deadline - Date.now());
        now = false;
        this.log.debug(`reconnect attempt ${this.attempts} in ${Math.round(delay)} ms`);
        this.apply({
          type: "connection",
          connection: { kind: "reconnecting", attempt: this.attempts, retryAt: Date.now() + delay, since, cause },
        });
        await wait(delay, until);
      } finally {
        stopWatchingNetwork();
        this.hurry = undefined;
      }
      if (stopping.aborted || this.network.offline()) {
        continue;
      }
      // Dialling reopens a session the router ended, and a call's in writing, without the agent
      // on the call: one on a call is looked up first, and left ended.
      const onCall = this.fold.state.isOnCall;
      // Looked up within the time a dial gets: a router that answers nothing answers this neither.
      const lookUp = async () => {
        const late = timeoutSignal(dialTimeoutMs);
        try {
          return await this.gone(anySignal([stopping, late.signal]));
        } finally {
          late.clear();
        }
      };
      if (onCall) {
        const gone = await lookUp();
        if (gone) {
          return this.confirmedGone(gone, cause);
        }
        if (stopping.aborted) {
          break;
        }
      }
      // A dial into a network that went quiet is never answered: it fails after a while instead.
      const late = timeoutSignal(dialTimeoutMs);
      try {
        const dialing = anySignal([stopping, late.signal]);
        const socket = await Socket.dial(this.client.backend, this.socketPath, this.resumeQuery(), dialing);
        if (stopping.aborted) {
          socket.close();
          break;
        }
        return socket;
      } catch (failure) {
        if (stopping.aborted) {
          break;
        }
        cause = late.signal.aborted
          ? new SocketClosedError(`the router did not open the socket within ${dialTimeoutMs} ms`)
          : failure instanceof Error
            ? failure
            : new Error(String(failure));
        this.log.info(`reconnect attempt ${this.attempts} failed (${described(cause)})`);
        // Said now, not once the look-up below is answered, which can take as long as a dial.
        this.apply({
          type: "connection",
          connection: { kind: "reconnecting", attempt: this.attempts, retryAt: Date.now(), since, cause },
        });
        // A browser is told nothing about why the socket was refused: the session says. A call's
        // is looked up before its next dial anyway.
        const gone = onCall ? undefined : await lookUp();
        if (gone) {
          return this.confirmedGone(gone, cause);
        }
      } finally {
        late.clear();
      }
    }
    return { kind: "disconnected", reason: "closed" };
  }

  /** Where the connection ends up once the router said the conversation is gone, said in the log. */
  private confirmedGone(gone: "ended" | "refused", cause: Error): Disconnected {
    this.log.warn(
      gone === "ended"
        ? "stopped reconnecting, the router says the conversation ended"
        : `stopped reconnecting, the router refused it (${described(cause)})`,
    );
    return confirmedGone(gone, cause);
  }

  /** What a socket dialled again asks for: what came after the last frame, and the last question's receipt. */
  private resumeQuery(): Record<string, string> {
    return {
      ...this.socketQuery,
      resumable: "true",
      ...(this.cursor ? { cursor: this.cursor } : {}),
      ...(this.awaiting ? { request_id: this.awaiting } : {}),
    };
  }

  /**
   * Whether the conversation is gone, `ended`, or this caller may no longer watch it, `refused`,
   * as the router answers for it over HTTP. Undefined when it is still there, or the router
   * could not be reached to say: the socket is worth dialling again either way.
   */
  private async gone(signal: AbortSignal): Promise<"ended" | "refused" | undefined> {
    try {
      // Not retried: the next dial is the retry.
      const answered = this.describing();
      const found = await this.client.get("/v1/agents/sessions/{id}", { path: { id: this.id }, signal, idempotent: false });
      // Only a session the router says has ended is over: one in a state a newer router added,
      // which this SDK has never heard of, is still worth dialling rather than taken for finished.
      const ended = (found.state as string) === "ended";
      // A session found over is shown with the end of its connection, in the one value the end is.
      answered(found, !ended);
      return ended ? "ended" : undefined;
    } catch (cause) {
      if (cause instanceof RouterError && cause.status === 404) {
        return "ended";
      }
      // Any other refusal is final too: asked again, the router would answer the same. Not a
      // timeout (408) or too many requests (429), which the next look-up may well get past.
      if (cause instanceof RouterError && cause.status >= 400 && cause.status < 500 && cause.status !== 408 && cause.status !== 429) {
        return "refused";
      }
      return undefined;
    }
  }

  /** What a socket that came back was told. Some of what moved the state may be gone when it is incomplete. */
  private resumed(frame: Frame): void {
    const command = nested(frame, "command");
    const resumption: Resumption = {
      complete: frame["complete"] !== false,
      ...(command ? { command: command as unknown as Schemas["CommandReceipt"] } : {}),
    };
    this.fold.apply({ type: "connection", connection: { kind: "connected", resumed: resumption } });
    this.fold.apply({ type: "resumed", complete: resumption.complete });
    this.log.info(`resumed, complete=${resumption.complete}`);
    if (!resumption.complete) {
      this.speechClock.release();
      // The router sends the calls still waiting to a socket that attaches, which asks again.
      if (this.asking.size > 0) {
        this.asking.clear();
        this.approvalsChanged();
      }
      if (resumption.command?.state === "interrupted") {
        this.askAgain(resumption.command.request_id);
      }
    }
  }

  /**
   * Asks the last question once more, under a new request id, when the router restarted while
   * answering it: it never reruns an interrupted command itself. Only the question asked
   * through `responses` that the receipt names, only once, and only if it was asked recently.
   */
  private askAgain(requestId: string): void {
    const question = this.question;
    if (!question || question.options.requestId !== requestId || Date.now() - question.at > ASK_AGAIN_WITHIN_MS) {
      return;
    }
    this.question = undefined;
    const options = { ...question.options, requestId: randomUUID() };
    this.awaiting = options.requestId;
    const stop = new AbortController();
    // Nobody waits on this request to be told it failed: the reply stays interrupted, as the
    // transcript already shows, and the person can ask again.
    const done = createResponse(this.client, this.id, question.text, options, { signal: stop.signal }).then(
      () => undefined,
      () => undefined,
    );
    const asking = { done, stop };
    this.askingAgain = asking;
    void done.finally(() => {
      if (this.askingAgain === asking) {
        this.askingAgain = undefined;
      }
    });
  }

  /**
   * Lets a question being asked again reach the router before the session is stopped, so the
   * router does not carry on the conversation just ended, but waits no longer than
   * `askAgainCloseWaitMs`: a router still down would otherwise hold `close()` for every retry
   * of the request. Past that the request is given up.
   */
  private async letAskingAgainLand(): Promise<void> {
    const asking = this.askingAgain;
    if (!asking) {
      return;
    }
    let timer: ReturnType<typeof setTimeout> | undefined;
    const late = new Promise<void>((resolve) => {
      timer = setTimeout(resolve, this.askAgainCloseWaitMs);
    });
    await Promise.race([asking.done, late]);
    clearTimeout(timer);
    asking.stop.abort();
    await asking.done;
  }

  /** Reads one socket until it closes, telling `watchdog` of everything that arrives. */
  private async read(socket: Socket, resumed: boolean, watchdog: Watchdog): Promise<void> {
    try {
      for await (const message of socket.messages()) {
        watchdog.heard();
        if (message instanceof Uint8Array) {
          continue;
        }
        if (message.type === "healthcheck") {
          // The socket's, not the conversation's: it has no cursor and is no event. Its interval
          // is the router's to set, within reason: outside it a router is wrong, and its word would
          // drop every socket the moment it opens, or never notice a dead one.
          const interval = number(message, "interval_ms") || DEFAULT_HEALTHCHECK_MS;
          watchdog.heard(Math.min(HEALTHCHECK_INTERVAL_MS.max, Math.max(this.healthcheckFloorMs, interval)));
          continue;
        }
        const asked = this.cursor;
        const cursor = text(message, "cursor");
        // A `resumed` names the newest frame, and what was missed comes after it: taken, a drop
        // before those are read would skip them for good. Only where there is no cursor yet, or
        // the one asked with is no good any more (a router that restarted numbers afresh).
        if (cursor && (message.type !== "resumed" || !this.cursor || message["complete"] === false)) {
          this.cursor = cursor;
        }
        // The first socket's only says where the stream starts.
        if (message.type === "resumed" && !resumed) {
          continue;
        }
        // Everything one frame moves is published as one value, and its event told after it.
        this.holding += 1;
        let event: SessionEvent | undefined;
        try {
          event = this.take(socket, message);
        } finally {
          this.holding -= 1;
        }
        // Complete or not: a router that kept only part of what was missed still sends that part.
        if (message.type === "resumed" && asked && cursor && cursor !== asked) {
          // What was missed follows, up to the frame this names. It is published once all of it
          // is in, rather than a frame at a time: a page would otherwise replay, in a blink,
          // everything that happened while the socket was away.
          const timer = setTimeout(() => this.replayed(), REPLAY_SETTLE_MS);
          (timer as { unref?: () => void }).unref?.();
          this.replay = { until: cursor, events: [], timer };
        }
        if (!this.replay) {
          this.publish();
          if (event) {
            this.deliver(event);
          }
          continue;
        }
        if (event) {
          this.replay.events.push(event);
        }
        if (message.type !== "resumed" && cursor && reached(cursor, this.replay.until)) {
          this.replayed();
        }
      }
    } finally {
      // A socket that closed part way through what it missed has no more of it to wait for.
      this.replayed();
    }
  }

  /**
   * Folds one frame into the state, answering the model's tool calls on the way. Returns the
   * event to tell of it, or undefined for a frame that is the session's own business.
   */
  private take(socket: Socket, message: Frame): SessionEvent | undefined {
    if (message.type === "resumed") {
      this.resumed(message);
    }
    this.settled(message);
    if (message.type === "joined" && typeof message["on_call"] === "boolean") {
      // Newer than the answer to any request asked so far, whenever that arrives.
      this.onCallAsOf = this.askedAbout;
      this.onCallFrames += 1;
      this.voice.heard(message["on_call"]);
    }
    if (message.type === "tool_call.finished" || message.type === "tool_ran") {
      // The call is settled: nothing more needs saying about it. Not `tool_result_ignored` or
      // `tool_approval_ignored`, which every watcher is sent for any watcher's answer: another
      // device's would take this one's back before it arrived.
      this.answers.delete(text(message, "tool_call_id"));
    }
    // Read here rather than off events(), so the state needs no reader of its own.
    this.speechClock.observe(message);
    this.fold.apply({ type: "frame", frame: message });

    if (message.type === "tool_call" && text(message, "name") === CameraFrames.toolName) {
      // Answered by the session rather than offered as a tool, and only by a device whose
      // camera is on and that the router asked: a video worker may be the one answering it.
      if (this.cameraFrames && message["run"] !== false) {
        void this.show(this.cameraFrames, message);
      }
      return undefined;
    }
    if (message.type === "tool_call") {
      // Every watcher is sent every call, and the router says which are to run it. One
      // from before it said holds the same rule: answering a tool held elsewhere would
      // beat whoever runs it, with an error.
      const functions = this.functionsFor(text(message, "name"));
      if (message["run"] === false || !functions?.has(text(message, "name"))) {
        return undefined;
      }
      const id = text(message, "id");
      // Allowed from the conversation before its arguments were known: this is the call
      // that answer was waiting for.
      const allowedShown = this.allowedShown.delete(id);
      // A call this session already answered, is running or is asking about, delivered
      // again, as the router does to a socket that attaches while it waits. Asking again
      // would put a settled question back in front of the person, and running it again
      // would do what it does twice.
      if (!allowedShown && (this.answered.has(id) || this.running.has(id) || this.asking.has(id))) {
        // Sent again while it waits: an answer that went into a socket that was dropping
        // never arrived, so it goes again.
        const kept = this.answers.get(id);
        if (kept && kept.sentOn !== socket) {
          this.sendAnswers(kept, socket);
        }
        return undefined;
      }
      // A caller who already said yes, on a voice call or to the call shown in the
      // conversation before it reached here, is not asked again.
      const allowed = message.approved === true || allowedShown;
      const approval = allowed ? undefined : functions.approval(text(message, "name"));
      if (approval) {
        this.hold(message, approval);
        return eventOf(message);
      }
      void this.runTool(message);
      return undefined;
    }
    if (message.type === "tool_cancel") {
      const id = text(message, "id");
      this.answers.delete(id);
      this.holds.answer(id, false);
      if (!this.holds.held(id)) {
        this.running.get(id)?.abort();
      }
      // No longer wanted, whether it was asked here or only shown in the conversation, which
      // may still show it waiting: an answer to it from there must not run it now, nor one
      // already given there that waits for the call's arguments.
      this.answered.add(id);
      this.allowedShown.delete(id);
      if (this.asking.delete(id)) {
        this.approvalsChanged();
      }
      return undefined;
    }
    if (message.type === "tool_held") {
      this.holds.answer(text(message, "id"), true);
    }
    return eventOf(message);
  }

  /**
   * Forgets the last question once the router says it is over, so a socket dialled again
   * stops asking after it: its `resumed` or `command_stopped` receipt, or its reply's message,
   * in a state it does not leave.
   */
  private settled(frame: Frame): void {
    if (!this.awaiting) {
      return;
    }
    const said =
      frame.type === "resumed" || frame.type === "command_stopped"
        ? nested(frame, "command")
        : frame.type === "conversation_updated"
          ? nested(frame, "message")
          : undefined;
    // The person's own message is written complete as it is asked; only the reply says it is over.
    const reply = frame.type !== "conversation_updated" || text(said ?? {}, "role") === "assistant";
    if (said && reply && text(said, "request_id") === this.awaiting && SETTLED.has(text(said, "state"))) {
      this.awaiting = "";
    }
  }

  /** Folds `input` in and publishes what it left, unless more is being folded in with it. */
  private apply(input: SessionInput): void {
    this.fold.apply(input);
    this.publish();
  }

  /**
   * Publishes the state as everything folded in so far leaves it. Nothing is told when nothing
   * changed, and nothing is published part way through a frame or through what a socket that
   * came back missed.
   */
  private publish(): void {
    if (this.holding === 0 && !this.replay) {
      this.state.next(this.fold.state);
    }
  }

  /** What a socket that came back missed is all in, or will not be: it shows, and its events are told. */
  private replayed(): void {
    const replay = this.replay;
    if (!replay) {
      return;
    }
    this.replay = undefined;
    clearTimeout(replay.timer);
    this.publish();
    // Told at once rather than a socket read apart, so a reader is given room for all of them,
    // kept until it has read them: the router replays no more than a reader holds, and one
    // reading along must not be taken to have fallen behind for it.
    // Bounded: room for one replay over the usual bound, so a reader that reads nothing through
    // several reconnects is still found behind rather than held without limit.
    for (const reader of this.readers) {
      reader.room = Math.min(reader.room + replay.events.length, BUFFERED_EVENTS);
    }
    for (const event of replay.events) {
      this.deliver(event);
    }
  }

  /**
   * The session as the router just described it: what the state's `session` is from now on,
   * which also says whether the agent is on its call.
   */
  /**
   * What takes the router's answer to a request about the session, asked now: the state's
   * `session` from then on, unless the answer to a request asked later already is. Answers can
   * arrive in another order than they were asked in, and an older one would put back what a
   * newer one changed, `isOnCall` included.
   */
  private describing(): (session: Schemas["Session"], publish?: boolean) => void {
    const asked = ++this.askedAbout;
    return (session, publish) => {
      if (asked > this.describedFrom) {
        this.describedFrom = asked;
        this.described(session, publish, asked <= this.onCallAsOf);
      }
    };
  }

  /**
   * Waits until `isOnCall` is `on`, as the router answered a change of voice it was asked for.
   * A `joined` frame read while that request was out wins over its answer, since it may be
   * newer, so the state can disagree with the answer for a moment: the frame was the earlier
   * change's, sent before the router made this one, and this one's own frame follows. Waiting
   * for it means a caller that reads `isOnCall` once voice started sees it on. A later `joined`
   * frame, the session ending or `ON_CALL_SETTLE_MS` ends the wait, whatever it says.
   */
  private async onCallSettled(on: boolean): Promise<void> {
    const frames = this.onCallFrames;
    const settled = (): boolean => this.fold.state.isOnCall === on || this.ended || this.onCallFrames !== frames;
    if (settled()) {
      return;
    }
    await new Promise<void>((resolve) => {
      const finish = (): void => {
        clearTimeout(timer);
        unsubscribe();
        resolve();
      };
      const timer = setTimeout(finish, ON_CALL_SETTLE_MS);
      const unsubscribe = this.state.subscribe(() => {
        if (settled()) {
          finish();
        }
      });
    });
  }

  private described(session: Schemas["Session"], publish = true, keepOnCall = false): void {
    const was = this.fold.state.isOnCall;
    this.holding += 1;
    try {
      this.fold.apply({ type: "session", session, keepOnCall });
      const on = this.fold.state.isOnCall;
      if (on !== was) {
        this.speechClock.voiceChanged(on);
      }
    } finally {
      this.holding -= 1;
    }
    if (publish) {
      this.publish();
    }
  }

  /**
   * Sends one answer to a tool call, and keeps it until the router says the call settled. One
   * written while the socket is away goes once it is back.
   */
  private answer(frame: Frame): void {
    this.held();
    if (this.ended) {
      throw new SocketClosedError("the conversation has ended");
    }
    const id = text(frame, "tool_call_id");
    const kept = this.answers.get(id) ?? { frames: [], sentOn: undefined };
    kept.frames.push(frame);
    this.answers.delete(id);
    this.answers.set(id, kept);
    // Bounded by the calls in flight, which a router that never says a call settled would not bound.
    if (this.answers.size > BUFFERED_EVENTS) {
      const oldest = this.answers.keys().next().value;
      if (oldest !== undefined) {
        this.answers.delete(oldest);
      }
    }
    const socket = this.socket;
    if (!socket?.open) {
      return;
    }
    if (kept.sentOn === socket) {
      socket.send(frame);
    } else {
      this.sendAnswers(kept, socket);
    }
  }

  /** Sends everything kept for one call on `socket`, which it then counts as sent on. */
  private sendAnswers(kept: { frames: Frame[]; sentOn: Socket | undefined }, socket: Socket): void {
    if (!socket.open) {
      return;
    }
    for (const frame of kept.frames) {
      socket.send(frame);
    }
    kept.sentOn = socket;
  }

  /**
   * Whether what is written into `socket` will arrive: it is open, and has not gone quiet. One
   * that heard nothing for a whole healthcheck interval may be gone without a word, and a frame
   * written into it would be lost until the watchdog drops it: the router is told over HTTP.
   */
  private writable(socket: Socket): boolean {
    return socket.open && !(socket === this.socket && this.watchdog?.quiet());
  }

  /**
   * Throws, as writing to a closed socket does, unless `socket` is coming back: it is being
   * dialled again, or dropped in a way that will be. A conversation that is over, or a socket
   * that closed for good, takes nothing more.
   */
  private comingBack(socket: Socket): void {
    if (this.ended) {
      throw new SocketClosedError("the conversation has ended");
    }
    const { kind } = this.fold.state.connection;
    if (kind !== "reconnecting" && kind !== "offline" && !this.redials(socket)) {
      throw new SocketClosedError();
    }
  }

  /**
   * Whether `socket`, once closed, is dialled again: it dropped rather than closed, the session
   * may reconnect, and this side did not stop watching. Not a reader so far behind that dialling
   * again would only fall behind again, nor a call the router stopped on its way down
   * (`restartEndedCall`).
   */
  private redials(socket: Socket): boolean {
    const dropped = socket.closedBy;
    const code = dropped instanceof SocketClosedError ? dropped.code : undefined;
    return (
      dropped !== undefined &&
      this.redialing !== undefined &&
      this.letGo !== "closed" &&
      !this.unwatching.signal.aborted &&
      code !== 4009 &&
      !this.restartEndedCall(socket)
    );
  }

  /**
   * Whether `socket` was closed by a router going down (1012) on a call the session opened on:
   * it took the agent off the call, and dialled again it would be reopened in writing, without
   * it. A chat moved onto a call since is carried on in writing, as on Swift and Kotlin, and so
   * is one whose call has stopped.
   */
  private restartEndedCall(socket: Socket): boolean {
    const dropped = socket.closedBy;
    return dropped instanceof SocketClosedError && dropped.code === 1012 && this.openedOnCall && this.fold.state.isOnCall;
  }

  /**
   * The session is over here, and `ended` says why: the last value of `state`, with its
   * connection, everything in flight settled and nothing waiting for the person, all at once.
   */
  private end(ended: Disconnected): void {
    clearTimeout(this.steady);
    this.answers.clear();
    // The button goes back to whatever it did before, rather than trying a socket that is gone.
    this.detachStop?.();
    this.detachStop = undefined;
    this.asking.clear();
    this.unfollowUser();
    // A socket this side closed says how it let go: of its own socket only, or for everyone.
    const connection: Disconnected = ended.reason === "closed" && this.letGo ? { ...ended, reason: this.letGo } : ended;
    this.holding += 1;
    try {
      this.speechClock.close();
      this.fold.apply({ type: "connection", connection });
    } finally {
      this.holding -= 1;
    }
    this.publish();
    this.ending.abort();
    for (const cancel of this.running.values()) {
      cancel.abort();
    }
    for (const reader of this.readers) {
      reader.wake?.();
    }
  }

  private hold(frame: Frame, approval: ToolApproval): void {
    let reason = "";
    if (approval.reasonArgument) {
      try {
        const args: unknown = JSON.parse(text(frame, "arguments") || "{}");
        const said = (args as Record<string, unknown> | null)?.[approval.reasonArgument];
        reason = typeof said === "string" ? said : "";
      } catch {
        // Arguments the model garbled carry no reason; the call itself still waits.
      }
    }
    const id = text(frame, "id");
    this.asking.set(id, {
      request: { id, name: text(frame, "name"), arguments: text(frame, "arguments"), approval, reason },
      frame,
    });
    this.approvalsChanged();
  }

  /**
   * Runs one change of the session's tools at a time, in the order they were asked for. A
   * function is put in place before the router is asked and taken back when it refuses, so two
   * changes interleaved across their requests could take back what the other put in place.
   */
  private oneAtATime<T>(change: () => Promise<T>): Promise<T> {
    const changed = this.changing.then(change);
    this.changing = changed.then(() => undefined, () => undefined);
    return changed;
  }

  /**
   * Takes the tool called `name` from the session and from what runs here. `absentIsFine`
   * settles a name whose last change was never settled: the router having no tool by it is as
   * good as withdrawing it.
   */
  /**
   * Withdraws `name` if the router holds it for this caller, and says whether it did: a 404 says
   * it does not, as for a name the session offers from elsewhere.
   */
  private async withdrawIfHeld(name: string): Promise<boolean> {
    try {
      await this.withdraw(name, false);
      return true;
    } catch (cause) {
      if (cause instanceof RouterError && cause.status === 404) {
        return false;
      }
      throw cause;
    }
  }

  private async withdraw(name: string, absentIsFine: boolean): Promise<void> {
    try {
      // Not retried: sent again after its answer was lost, the 404 would say the router had no
      // tool by the name when it was this request that withdrew it.
      await this.client.delete("/v1/agents/sessions/{id}/tools/{name}", {
        path: { id: this.id, name },
        idempotent: false,
      });
    } catch (cause) {
      if (!(absentIsFine && cause instanceof RouterError && cause.status === 404)) {
        // Not refused, the router may have withdrawn it, so it is still run here until a later
        // change of the name settles it.
        if (!refusal(cause)) {
          this.unsettled.add(name);
        }
        throw cause;
      }
    }
    this.added.delete(name);
    this.unsettled.delete(name);
    this.withdrawn.add(name);
  }

  /**
   * The functions that run the tool called `name`: the ones `addTools` added it in, none once
   * `removeTool` withdrew it, else the session's own.
   */
  private functionsFor(name: string): Tools | undefined {
    return this.added.get(name) ?? (this.withdrawn.has(name) ? undefined : this.tools);
  }

  /**
   * The functions that run the session's tools now, in a `Tools` of their own: those it was
   * opened with less the ones withdrawn, and the ones added since, a name whose change was
   * never settled included.
   */
  private current(): Tools {
    const running = new Map<string, Tools>();
    const names = [...(this.tools?.declared() ?? []).map(({ name }) => name), ...this.added.keys()];
    for (const name of names) {
      const functions = this.functionsFor(name);
      if (functions) {
        running.set(name, functions);
      }
    }
    return Tools.of(running);
  }

  /** Puts the calls waiting now into the state. */
  private approvalsChanged(): void {
    this.apply({ type: "approvals", approvals: [...this.asking.values()].map(({ request }) => request) });
  }

  /**
   * Runs one of the caller's functions and answers the model with what it said.
   *
   * A failure is reported rather than dropped: the model is mid-sentence waiting for this,
   * and it can only say something useful about a tool that did not work if it is told that
   * it did not work.
   */
  private async runTool(frame: Frame): Promise<void> {
    const id = text(frame, "id");
    const name = text(frame, "name");
    const result: Record<string, unknown> = { type: "tool_result", tool_call_id: id };
    // A durable request's result is only accepted back with the request and turn it names.
    for (const key of ["request_id", "turn_id"]) {
      if (text(frame, key)) {
        result[key] = text(frame, key);
      }
    }

    const cancel = new AbortController();
    this.running.set(id, cancel);
    // Answered by this session from here on, also once it has finished and left `running`: the
    // same call delivered again afterwards is not run again.
    this.answered.add(id);
    const functions = this.functionsFor(name);
    try {
      if (!functions) {
        throw new Error(`${name} was asked for, and no tools are registered`);
      }
      const line = socketLine((sent) => this.socket?.open && this.socket.send(sent), this.holds);
      const toolCallContext = toolCallContextOf(frame, this.id, line, this.ending.signal);
      result["output"] = await functions.call(name, text(frame, "arguments"), cancel.signal, toolCallContext);
    } catch (cause) {
      // What the model is told is the tools' own choice (`onError`), since it may repeat it.
      result["error"] = functions ? functions.failure(name, id, cause) : (cause as Error).message;
    } finally {
      this.running.delete(id);
      this.holds.forget(id);
    }

    if (!this.ended) {
      this.answer(result);
    }
  }

  /**
   * Answers the router's request for frames with the ones the camera showed at the moment it
   * names: what the frames are, then the frames, oldest first. Nothing recent enough is said
   * as the answer rather than as a failure, as the router's own video workers say it, so the
   * agent can ask the person to show it again.
   */
  private async show(frames: CameraFrames, frame: Frame): Promise<void> {
    const result: Record<string, unknown> = { type: "tool_result", tool_call_id: text(frame, "id") };
    for (const key of ["request_id", "turn_id"]) {
      if (text(frame, key)) {
        result[key] = text(frame, key);
      }
    }

    const asked = argumentsOf(frame);
    const at = typeof asked["at_ms"] === "number" ? asked["at_ms"] : Date.now();
    const limit = typeof asked["limit"] === "number" ? asked["limit"] : 1;
    try {
      const selected = await frames.read(at, limit);
      const described = JSON.stringify({
        clock: "device_unix_ms",
        frames: selected.map((each) => ({
          captured_at_ms: Math.floor(each.capturedAt),
          frame_id: `camera-${each.id}`,
        })),
        source: "camera",
      });
      // Pictures make the output an array of parts, which is how the router takes them.
      result["output"] = [
        { type: "text", text: described },
        ...selected.map((each) => ({
          type: "image_url",
          image_url: { url: `data:image/jpeg;base64,${each.jpeg}` },
        })),
      ];
    } catch (cause) {
      result["output"] = cause instanceof Error ? cause.message : String(cause);
    }

    if (!this.ended) {
      this.answer(result);
    }
  }

  private async openChat(): Promise<SessionChat> {
    const channel = this.conversationId;
    if (!channel) {
      throw new ConfigurationError(
        "this session keeps no transcript, so there is no channel to read: an incognito " +
          "session never has one",
      );
    }
    // The wire writes the channel as type:id, which is what the backend calls a
    // conversation. Splitting it here keeps that spelling out of the caller's way.
    const [type, ...rest] = channel.split(":");

    const connected = await this.client.peers.chat();
    const opened: SessionChat = { client: connected, channel: connected.channel(type ?? "agent", rest.join(":")) };
    // A rewind another device made, or this one, hides messages this client already holds.
    // Not followed for a session closed while the channel opened: nothing would stop it.
    // Nor is its stop button attached, which would interrupt a session that has ended.
    if (this.letGo !== "closed") {
      this.unfollowRewinds?.();
      this.unfollowRewinds = followRewinds(connected, opened.channel, channel);
      this.detachStop?.();
      // Nor for a session whose socket has already ended, which has nothing left to interrupt.
      this.detachStop = this.ended ? undefined : interruptsOnStop(opened.channel, () => this.interrupt());
    }
    this.chatOpened = opened;
    return opened;
  }

  /**
   * What a regenerate, an edit or an activation does to the open channel: notes what it holds
   * before the request goes, and drops what the answer's `rewound_to` hid of that once it
   * comes back. A channel not opened yet holds nothing, and is not opened for this.
   */
  private branching(): (rewoundTo: Schemas["RewoundTo"] | undefined) => void {
    const channels = new Set(this.alsoPruned);
    if (this.chatOpened) {
      channels.add(this.chatOpened.channel);
    }
    const held = [...channels].map((channel) => [channel, heldIds(channel)] as const);
    return (rewoundTo) => {
      if (rewoundTo) {
        for (const [channel, before] of held) {
          pruneRewound(channel, rewoundTo, before);
        }
      }
    };
  }

  /**
   * @internal Has a regenerate, an edit or an activation of this session drop what it hid from
   * `channel` too, until the returned function is called: a channel the conversation is shown
   * from that this session did not open, which the same object as its own costs nothing.
   */
  prunes(channel: unknown): () => void {
    this.alsoPruned.add(channel);
    return () => {
      this.alsoPruned.delete(channel);
    };
  }

  private async openVideo(): Promise<SessionVideo> {
    if (!this.fold.state.isOnCall) {
      throw new ConfigurationError(
        "this conversation is held in writing, so there is no call to join",
      );
    }

    const connected = await this.client.peers.video();
    return { client: connected, call: connected.call("agent", this.id) };
  }

  private deliver(event: SessionEvent): void {
    for (const handler of [...(this.handlers.get(event.kind) ?? [])]) {
      try {
        handler(event);
      } catch (cause) {
        // A handler runs on the socket's read, which one mistake must not stop.
        reportListenerError(cause, this.log, `${event.kind} events`);
      }
    }
    if (this.readers.size === 0) {
      this.backlog.push(event);
      if (this.backlog.length > BUFFERED_EVENTS) {
        this.backlog.shift();
      }
      return;
    }
    for (const reader of this.readers) {
      if (reader.queue.length >= BUFFERED_EVENTS + reader.room) {
        reader.behind = true;
      } else if (!reader.behind) {
        reader.queue.push(event);
      }
      reader.wake?.();
    }
  }
}

/**
 * The agent talking on a session's call, `agent:<session id>`.
 *
 * Typed and spoken turns are one conversation, with one history and one channel, whether
 * voice is on or not.
 */
export class Voice {
  private readonly client: Client;
  private readonly sessionId: string;
  private readonly describing: () => (session: Schemas["Session"]) => void;
  private readonly settled: (on: boolean) => Promise<void>;
  private readonly onCall: () => boolean;
  private putOn: boolean;
  /**
   * `start()` was asked and its own `joined` with `on_call` has not been read yet: a `joined`
   * saying the agent left, read meanwhile, was sent before the router put it on, and is no news.
   */
  private joining = false;

  /**
   * `describing`, asked as each change goes, takes the session as the router answered it, and
   * `settled` waits for the state to say what the answer did.
   */
  constructor(
    client: Client,
    sessionId: string,
    describing: () => (session: Schemas["Session"]) => void,
    settled: (on: boolean) => Promise<void> = async () => undefined,
    openedOnCall = false,
    onCall: () => boolean = () => false,
  ) {
    this.putOn = openedOnCall;
    this.onCall = onCall;
    this.client = client;
    this.sessionId = sessionId;
    this.describing = describing;
    this.settled = settled;
  }

  /**
   * @internal Whether the agent is on the call by this client's doing: the session was on it
   * when this client opened it, or `start()` put it there, and `stop()` has not taken it off
   * since. Unlike the state's `isOnCall`, a call another device started after that does not
   * count.
   */
  get startedHere(): boolean {
    return this.putOn;
  }

  /**
   * @internal A `joined` said whether the agent is on the call. Taken off it, here or elsewhere,
   * this client no longer put it there: a call started again is the starter's to end.
   */
  heard(onCall: boolean): void {
    if (onCall) {
      this.joining = false;
    } else if (!this.joining) {
      this.putOn = false;
    }
  }


  /**
   * Has the agent join the call and carry the conversation on there. Already on does nothing.
   * The state's `isOnCall` says it is there once this resolves.
   */
  async start(): Promise<Schemas["Session"]> {
    const answered = this.describing();
    // Already on, the router sends no `joined` for this.
    this.joining = !this.onCall();
    let started: Schemas["Session"];
    try {
      started = await this.client.post("/v1/agents/sessions/{id}/voice", {
        path: { id: this.sessionId },
      });
    } catch (cause) {
      this.joining = false;
      throw cause;
    }
    answered(started);
    this.putOn = true;
    await this.settled(Boolean(started.call_id));
    return started;
  }

  /** Takes the agent off the call and carries the conversation on in writing. Already off does nothing. */
  async stop(): Promise<Schemas["Session"]> {
    const answered = this.describing();
    const stopped = await this.client.delete("/v1/agents/sessions/{id}/voice", {
      path: { id: this.sessionId },
    });
    answered(stopped);
    this.putOn = false;
    this.joining = false;
    await this.settled(Boolean(stopped.call_id));
    return stopped;
  }
}

/**
 * Whether a change of the session's tools failed with the router refusing it, which changed
 * nothing. Only a 4xx says so: a 5xx can come from a gateway in front of a router that made the
 * change, and an answer that was lost or could not be read says nothing.
 */
function refusal(cause: unknown): boolean {
  return cause instanceof RouterError && cause.status >= 400 && cause.status < 500;
}

/** As much of a stream-chat `Channel` as the stop button of Stream Chat's composers calls. */
interface StopsAIResponse {
  stopAIResponse(): Promise<void>;
}

/**
 * Makes the channel's `stopAIResponse`, which the default stop button of Stream Chat's composers
 * calls, stop the reply through `interrupt`. What the button did before still runs after: Stream
 * Chat's own only sends `ai_indicator.stop`, which the agent does not act on, but the views that
 * follow it need it, such as a reply that stops typing itself out. Returns what gives the channel
 * back what it had, undefined for a channel that has no `stopAIResponse`.
 */
/**
 * The stop hooks sessions have put on channels, and what each found there: a hook let go of
 * while another session's was on top of it stays in that one's chain until the top one goes,
 * which then puts back what the dead one found rather than the dead one.
 */
const stopHooks = new WeakMap<object, { readonly before: () => Promise<void>; readonly setOnChannel: boolean; released: boolean }>();

function interruptsOnStop(channel: unknown, interrupt: () => Promise<void>): (() => void) | undefined {
  if (typeof channel !== "object" || channel === null) {
    return undefined;
  }
  // Whatever the button calls now, not only Stream Chat's own from the class: the client hands
  // every caller the same channel object, so an app may have set its own on it, or another
  // session still holding the channel its hook. Replacing either would lose it for good.
  const stoppable = channel as Partial<StopsAIResponse>;
  const before = stoppable.stopAIResponse;
  if (typeof before !== "function") {
    return undefined;
  }
  const setOnChannel = Object.prototype.hasOwnProperty.call(channel, "stopAIResponse");
  // Dropped once let go of, so a hook left in another's chain holds no session.
  let interrupting: (() => Promise<void>) | undefined = interrupt;
  const stop = async (): Promise<void> => {
    if (interrupting) {
      try {
        // Over HTTP while the socket is away, so a blip does not leave the reply running.
        await interrupting();
      } catch {
        // The router could not be told, and the button must still do what it did before
        // rather than reject.
      }
    }
    await before.call(channel);
  };
  const hook = { before, setOnChannel, released: false };
  stopHooks.set(stop, hook);
  stoppable.stopAIResponse = stop;
  return () => {
    interrupting = undefined;
    hook.released = true;
    // Let go of out of order, under another session's hook, this one only passes through.
    if (stoppable.stopAIResponse !== stop) {
      return;
    }
    // What this one found, past any hooks under it that were let go of already.
    let restored = { before, setOnChannel };
    for (let under = stopHooks.get(before); under?.released; under = stopHooks.get(restored.before)) {
      restored = { before: under.before, setOnChannel: under.setOnChannel };
    }
    if (restored.setOnChannel) {
      stoppable.stopAIResponse = restored.before;
    } else {
      delete stoppable.stopAIResponse;
    }
  };
}

/** A tool call's arguments, which arrive as a JSON object encoded as a string. Garbled ones are none. */
function argumentsOf(frame: Frame): Frame {
  const given = frame["arguments"];
  if (typeof given === "object" && given !== null && !Array.isArray(given)) {
    return given as Frame;
  }
  try {
    const parsed: unknown = JSON.parse(typeof given === "string" ? given : "{}");
    return typeof parsed === "object" && parsed !== null && !Array.isArray(parsed)
      ? (parsed as Frame)
      : {};
  } catch {
    return {};
  }
}

/**
 * A connector tool call the provider refused because the person's own connection lacks access
 * it asked for, and the step-up consent the router began for it. The old grant keeps working
 * until the step-up succeeds, and the same call works afterwards in the same session.
 *
 * A page finishes it as it does any consent: it opens `launchUrl` in a popup from a page of the
 * session's `return_url` origin and posts it `handoffToken`. A native app, such as one in React
 * Native, whose session was opened with a `return_url` in its own scheme opens `authorizationUrl`
 * in its web authentication session with that scheme as the callback instead, and the router
 * carries the consent back to the app. In a session opened with no `return_url`, the launch page
 * waits for a page of the dashboard to hand it the token, so neither can finish it.
 */
export interface ConnectorScopeRequired {
  /** The binding's alias. */
  readonly name: string;
  readonly connectorId: string;
  readonly connectionId: string;
  /** What the provider asked for, empty for a claims challenge. */
  readonly scopes: readonly string[];
  readonly authorizationId: string;
  readonly launchUrl: string;
  readonly handoffToken: string;
  /**
   * What a native app opens to grant it: `launchUrl` with `handoffToken` in its fragment, which no
   * server and no Referer sees. Empty when the event named no launch page.
   */
  readonly authorizationUrl: string;
  /** When the consent stops being offered, if the router said. */
  readonly expiresAt?: Date;
}

/** The step-up a `connector_scope_required` event asks for, or undefined for any other event. */
export function connectorScopeRequiredOf(event: SessionEvent): ConnectorScopeRequired | undefined {
  if (event.kind !== "connector_scope_required") {
    return undefined;
  }
  const { frame } = event;
  const scopes = Array.isArray(frame["scopes"])
    ? frame["scopes"].filter((scope): scope is string => typeof scope === "string")
    : [];
  const expires = Date.parse(text(frame, "expires_at"));
  const launchUrl = text(frame, "launch_url");
  const handoffToken = text(frame, "handoff_token");
  return {
    name: text(frame, "name"),
    connectorId: text(frame, "connector_id"),
    connectionId: text(frame, "connection_id"),
    scopes,
    authorizationId: text(frame, "authorization_id"),
    launchUrl,
    handoffToken,
    authorizationUrl: launchUrl && handoffToken ? `${launchUrl}#handoff_token=${handoffToken}` : "",
    ...(Number.isFinite(expires) ? { expiresAt: new Date(expires) } : {}),
  };
}

/**
 * Whether the frame at `cursor` is the one at `until`, or one after it. A cursor names a stream
 * and a place in it, `<stream>.<number>`; any other is only ever the one it equals.
 */
function reached(cursor: string, until: string): boolean {
  if (cursor === until) {
    return true;
  }
  const [stream, place] = placeOf(cursor);
  const [untilStream, untilPlace] = placeOf(until);
  return stream !== "" && stream === untilStream && place >= untilPlace;
}

function placeOf(cursor: string): [stream: string, place: number] {
  const dot = cursor.lastIndexOf(".");
  const place = dot === -1 ? Number.NaN : Number(cursor.slice(dot + 1));
  return Number.isInteger(place) ? [cursor.slice(0, dot), place] : ["", 0];
}

/** Fills in the fields the frames that carry them have in common. */
export function eventOf(frame: Frame): SessionEvent {
  const who = nested(frame, "participant");
  return {
    kind: frame.type ?? "",
    text: text(frame, "text"),
    interrupted: flag(frame, "interrupted"),
    pendingWork: flag(frame, "pending_work"),
    error: text(frame, "error"),
    frame,
    ...(who
      ? {
          participant: {
            id: text(who, "id"),
            userId: text(who, "user_id"),
            name: text(who, "name"),
          },
        }
      : {}),
  };
}

/**
 * Where a call looked up after a drop ended up. One the router says has ended is over, not
 * lost: the drop that came before is no failure, and a device on its call leaves it. One it
 * refused keeps the drop, since the conversation may well go on for somebody allowed to watch.
 */
function confirmedGone(gone: "ended" | "refused", cause: Error): Disconnected {
  return gone === "ended" ? { kind: "disconnected", reason: "ended" } : { kind: "disconnected", reason: gone, cause };
}

/** Where a session's socket is dialled, with what, and how it is dialled again once it drops. */
interface Dialling {
  path: string;
  query: Record<string, string>;
  redialing: Required<ReconnectOptions> | undefined;
}

/** How session `id`'s socket is dialled. Throws for reconnect options that make no sense. */
function dialling(id: string, options: SessionOptions): Dialling {
  const redialing = reconnectOptionsOf(options.reconnect);
  // A frame on a schedule, so a socket whose network went away without a close is noticed:
  // a browser is never shown the WebSocket pings that would say so. A router older than
  // healthchecks ignores it.
  const query: Record<string, string> = { healthcheck: "true" };
  if (redialing) {
    // So a socket that drops can be dialled again and be sent what it missed.
    query["resumable"] = "true";
  }
  if (options.interim) {
    query["interim"] = "true";
  }
  if (options.decisions === false) {
    query["decisions"] = "false";
  }
  return { path: `/v1/agents/sessions/${encodeURIComponent(id)}/events`, query, redialing };
}

/** Opens the socket, giving up after the dial timeout, or when `stopping` aborts. */
async function dial(client: Client, how: Dialling, stopping?: AbortSignal): Promise<Socket> {
  // A network that answers nothing would otherwise hold the open for minutes.
  const { dialTimeoutMs } = how.redialing ?? RECONNECT_DEFAULTS;
  const late = timeoutSignal(dialTimeoutMs);
  const signal = stopping ? anySignal([late.signal, stopping]) : late.signal;
  return Socket.dial(client.backend, how.path, how.query, signal)
    .catch((cause: unknown) => {
      throw late.signal.aborted
        ? new SocketClosedError(`the router did not open the socket within ${dialTimeoutMs} ms`)
        : cause;
    })
    .finally(late.clear);
}
