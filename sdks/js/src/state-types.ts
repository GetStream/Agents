import type { Call, StreamVideoClient } from "@stream-io/video-client";

import type { AgentActivity, AgentChatMessage } from "./agent-chat.js";
import type { StreamUser } from "./backend.js";
import type { Schemas } from "./client.js";
import type { ReasoningStep, Turn as TurnWithToolSteps } from "./conversation.js";
import type { ConnectionState } from "./reconnect.js";
import type { Session, ToolApprovalRequest } from "./session.js";
import type { SpeechSnapshot } from "./speech.js";
import type { VoiceStatus } from "./voice-session.js";

/*
 * The state every public object of this package holds, as it will be once each exposes one
 * `StateStore` as `state`. Types only: nothing reads or writes these yet, and no entry exports
 * them. They are here first so the shape can be agreed before anything is built on it, since a
 * field renamed, retyped or given another meaning afterwards is a breaking release.
 *
 * What holds for all of them:
 *
 * - One store per object, and one fact in one place. A value that can be worked out from others
 *   is kept only in the store that holds everything it is worked out from, and is written in
 *   the same update as they are, so the two are never seen to disagree.
 * - Nothing is here that a page or Stream's AI components do not read. A field can be added in a
 *   minor release; one cannot be taken away in less than a major one.
 * - Every state is a new frozen object when something in it changed, and each field keeps its
 *   identity until that field changes, so a selector returning fields as they are stays quiet.
 * - A union that names a kind, a reason or a status can gain a member in a minor release: a
 *   `switch` over one needs a `default`.
 * - Names are the ones the Swift, Kotlin and Dart packages use where those agree: `failure`,
 *   `session`, `approvals`, `toolCalls`, `isMuted`, `isCameraEnabled`.
 */

/**
 * What the agent is doing, for a listening or thinking indicator. Not whether the conversation
 * is still going, which `SessionState.connection` says: once that is `disconnected`, this is
 * `idle`.
 *
 * - `idle`: waiting to be spoken to.
 * - `listening`: somebody is talking and being transcribed. Only a session opened with
 *   `interim` hears of it.
 * - `responding`: the model is answering, or has work of the reply still to come.
 * - `working`: skills are thinking, named in `skills` so a page can say what about.
 *
 * More kinds can be added in a minor release.
 */
export type SessionActivity = {
  readonly kind: "idle" | "listening" | "responding" | "working";
  /** The skills thinking, while `kind` is `working`. Empty otherwise. */
  readonly skills: readonly string[];
};

/**
 * What the agent last reported going wrong. Errors arrive as frames rather than being thrown,
 * because nobody is awaiting the socket.
 */
export type AgentFailure = {
  /** What went wrong, as the router put it. */
  readonly message: string;
  /**
   * Which part of the agent it came from, as the router names it: `stt`, `llm`, `sts`, `tts`,
   * or the empty string when it named none. A call shows "can't hear you" for one and "can't
   * speak" for another.
   */
  readonly context: string;
  /** When it was reported, in milliseconds since the epoch. */
  readonly at: number;
};

/**
 * A tool call in an agent turn: only which call, since what was called and how it is going is
 * the call's own record, `SessionState.toolCalls.get(id)`.
 */
export type ToolCallStep = {
  readonly kind: "tool_call";
  /** The call's id, which `session.decide` answers it by while it waits in `approvals`. */
  readonly id: string;
};

/** One thing the agent did in a turn. More kinds can be added in a minor release. */
export type TurnStep = ReasoningStep | ToolCallStep;

/** One thing said in a conversation. */
export type Turn = Omit<TurnWithToolSteps, "steps"> & {
  /**
   * What the agent did on its way to the turn's text, in order: each round of the model's
   * thinking on a written reply, and each tool it called. Never set on a participant's turn.
   */
  readonly steps?: readonly TurnStep[];
};

/**
 * One tool call as the session last reported it, whichever process runs it: the router's own
 * record, and what whoever runs it last said about how it is going.
 */
export type ToolCall = Schemas["ToolCallState"] & {
  /**
   * What whoever runs the call last said about how it is going (`tool_update`), or the empty
   * string. Words it asked to have said as written are a line of the reply, and are not here.
   */
  readonly summary: string;
};

/** Everything a session knows, as one value: `session.state`. */
export type SessionState = {
  /**
   * The session as the router last described it: its id, title, modality, call and whether it
   * is live. As it was opened, then as each `update`, `pin` and voice change answered.
   */
  readonly session: Schemas["Session"];
  /**
   * Where the session's socket is, and the one place that says whether the conversation is
   * still being followed: `disconnected` says why it is not, including `detached` for a client
   * that let go of a conversation which goes on, and `signed_out`.
   */
  readonly connection: ConnectionState;
  /**
   * The turns this client holds, oldest first: what it typed, what was transcribed on the call,
   * and the agent's replies as they were written. They may not reach back to the start of the
   * conversation.
   */
  readonly turns: readonly Turn[];
  /** The tool calls of those turns by id, in the order they started. Finished calls stay. */
  readonly toolCalls: ReadonlyMap<string, ToolCall>;
  /** Calls of this client's functions that ask first, waiting for the person, oldest first. */
  readonly approvals: readonly ToolApprovalRequest[];
  /** What the agent is doing. */
  readonly activity: SessionActivity;
  /**
   * What the agent last reported going wrong, or undefined. It lasts until the agent shows it
   * works again: it next hears, starts answering or speaks.
   */
  readonly failure: AgentFailure | undefined;
  /**
   * Whether the agent is on the session's call, whoever put it there: this client, another
   * device, or the agent leaving by itself.
   */
  readonly isOnCall: boolean;
  /** Where the agent's voice last was, or undefined before it spoke. */
  readonly speech: SpeechSnapshot | undefined;
  /** Whether a reply is written that the voice has still to say. */
  readonly isAwaitingSpeech: boolean;
};

/** The thinking of one reasoning step of a reply so far, as its live updates left it. */
export type ReasoningText = {
  readonly text: string;
  /** How far into the step's thinking `text` reaches, in code points. */
  readonly end: number;
};

/**
 * Why a conversation couldn't be shown. `kind` says which: `open`, its session couldn't open,
 * or `load`, its messages couldn't be read. More kinds can be added in a minor release.
 */
export type AgentChatFailure = Error & { readonly kind: "open" | "load" };

/** A written conversation with an agent, as one value: `chat.state`. */
export type AgentChatState<M extends AgentChatMessage = AgentChatMessage> = {
  /**
   * The session the conversation is held in, once something needed it. Another one after a
   * drop the first did not come back from. What the agent is doing there and where its socket
   * is are that session's own `state`.
   */
  readonly session: Session | undefined;
  /** The conversation's messages, oldest first, with what the session shows live laid over them. */
  readonly messages: readonly M[];
  /** Whether the channel holds messages older than those loaded. */
  readonly hasOlderMessages: boolean;
  /**
   * Whether the first page of messages is in, or there is none to wait for: a new conversation,
   * an incognito one once its session opens, and one whose session couldn't open, which `failure`
   * then says why of.
   */
  readonly isLoaded: boolean;
  /**
   * What the agent is doing in this conversation, or undefined: the session's activity, and a
   * reply it failed to write since this conversation began following the session.
   */
  readonly activity: AgentActivity | undefined;
  /** Each reply's live thinking, by message id and then by reasoning step id. */
  readonly reasoning: Readonly<Record<string, Readonly<Record<string, ReasoningText>>>>;
  /**
   * Whether something was asked in the conversation. A new conversation joins a list of
   * conversations then, and not before.
   */
  readonly isUsed: boolean;
  /** Why the conversation couldn't be shown, or undefined. */
  readonly failure: AgentChatFailure | undefined;
};

/** A call with an agent, as one value: `voice.state`. */
export type VoiceState = {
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
  /** Why joining, the microphone or the camera failed, or why the session ended under the call. */
  readonly failure: Error | undefined;
};

/** A worker's connection to the router, as one value: `dispatch.state`. */
export type DispatchState = {
  /** Where the worker's socket is. */
  readonly connection: ConnectionState;
  /** The id the router gave this worker, once connected. */
  readonly workerId: string | undefined;
  /** How many calls and messages this worker is handling. */
  readonly activeCount: number;
};

/** Who a client acts for, as one value: `client.state`. */
export type ClientState = {
  /**
   * The person signed in, or undefined. Only an id when the client was given no more than
   * that. A session opened as one person lets go of its conversation when another signs in.
   */
  readonly user: StreamUser | { readonly id: string } | undefined;
};
