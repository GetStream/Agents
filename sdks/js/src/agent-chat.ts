import { StateStore } from "@stream-io/state-store";

import { writtenByAgent } from "./agent-messages.js";
import { ConversationClosedError, RouterError, ToolCallNotShownError } from "./errors/index.js";
import { onPruned } from "./branches.js";
import { LiveUI } from "./live-ui.js";
import { agentsLoggerSystem, described } from "./logger.js";
import { publishChanged } from "./publish.js";
import { mergeReasoning, reasoningWindowOf } from "./reasoning.js";
import type { AudioSource, CreateResponseOptions, ImageSource, UIAction } from "./responses.js";
import { messageField } from "./message-field.js";
import type { Session, ToolDecision } from "./session.js";
import { isLive } from "./session-state.js";
import type { AgentChatFailure, AgentChatState, SessionState } from "./state-types.js";
import { TurnMessages } from "./turn-messages.js";

/** How many messages are read at a time, unless `pageSize` says otherwise. */
export const AGENT_CHAT_PAGE_SIZE = 30;

/**
 * Opens a conversation's session: carries on `sessionId`, or starts a new conversation without
 * one. Usually `sessions.attach(id, { tools })` or `sessions.create({ tools, … })`.
 */
export type OpenAgentSession = (sessionId: string | undefined) => Promise<Session>;

/**
 * What the agent is doing besides what its reply shows, from the session's socket:
 *
 * - `thinking`: the model is answering.
 * - `working`: skills are running, named in `skills`.
 * - `failed`: the agent couldn't write its reply. `context` is the part of the agent that failed,
 *   as the router names it (`llm`, or empty when it named none). It lasts until the agent answers
 *   again.
 */
export type AgentActivity =
  | { readonly kind: "thinking" }
  | { readonly kind: "working"; readonly skills: readonly string[] }
  | { readonly kind: "failed"; readonly context: string };

/** A Stream Chat message, as stream-chat 9 or 10 hands it over. */
export interface AgentChatMessage {
  readonly id: string;
}

export type { AgentChatFailure, AgentChatState, ReasoningText } from "./state-types.js";

export interface AgentChatOptions {
  /** The conversation to carry on, or undefined for a new one. */
  sessionId?: string | undefined;
  /** Opens the session, the first time something needs it. */
  open: OpenAgentSession;
  /** How many messages are read at a time. */
  pageSize?: number;
  /**
   * @internal Lets go of a session in place of the chat's own choice between deleting, detaching
   * and ending it: `done` once the chat is done with it, on `close` or when it closed while the
   * session opened, and otherwise because its channel could not be read, to be opened again.
   * `created` says the opening created it, as a new conversation. With it, the chat never
   * deletes a session: whoever opens it decides what becomes of it. A session this client put on
   * a call is still ended on `close`, whatever it says, so the agent isn't left on the line.
   */
  release?: (session: Session, done: boolean, created: boolean) => Promise<void>;
}

/** What `send` takes besides the text. */
export interface AgentChatSendOptions {
  images?: ImageSource[];
  /** A voice note to answer, which the text may then leave empty. */
  audio?: AudioSource;
  reasoningEffort?: string;
  /** What the person did in a reply's generated UI, which the text says in their words. */
  uiAction?: UIAction;
  /** The id the router answers the question once under, and stores the person's message under. */
  requestId?: string;
}

/**
 * A conversation with an agent held in writing: the messages of the channel the router keeps it
 * in, each reply's whole thinking, what the agent is doing, and asking.
 *
 * The router writes everything there. Asking goes through the session, which records the question
 * in the channel and answers it there: the reply's text, and its steps (each round of reasoning and
 * each tool call) as attachments.
 *
 * The session opens only once something needs it, such as a question, so a new conversation the
 * person only looked at is never created. A new conversation's session that was opened but never
 * asked anything is deleted when the chat closes, so it isn't left in the list.
 *
 * Make one per conversation, and close it when the conversation is left. In React, make it in an
 * effect and close it in that effect's cleanup, so StrictMode's second mount makes a fresh one:
 *
 * ```ts
 * useEffect(() => {
 *   const chat = new AgentChat({ sessionId, open });
 *   setChat(chat);
 *   return () => void chat.close();
 * }, [sessionId]);
 * ```
 *
 * It reads the channel with stream-chat 9 or 10, whichever `session.chat()` opens it on.
 */
export class AgentChat<M extends AgentChatMessage = AgentChatMessage> {
  /**
   * The conversation, as one value: its messages, each reply's thinking, what the agent is
   * doing and the session it is held in. Follow a part of it with `subscribeWithSelector`, or
   * in React with `useStateStore` of the `/react` entry.
   */
  readonly state: StateStore<AgentChatState<M>>;

  /** The UI the session's socket has for a reply, laid over its message ahead of Stream Chat's copy. */
  private readonly liveUI = new LiveUI();
  /**
   * Each reply's thinking so far, as `state.reasoning` is to be: built up while several
   * messages are read, then published with them.
   */
  private thought: AgentChatState<M>["reasoning"] = Object.freeze({});

  private readonly sessionId: string | undefined;
  private readonly openSession: OpenAgentSession;
  private readonly pageSize: number;
  private readonly release: ((session: Session, done: boolean, created: boolean) => Promise<void>) | undefined;
  private reader: ChannelReader | undefined;
  /** The channel `reader` reads, which the session drops rewound messages from. */
  private channel: unknown;
  private rawMessages: readonly M[] = [];
  private readonly stops: (() => void)[] = [];
  private readonly stopFollowingSession: () => void;
  /** The session followed for what the agent is doing, and what is read of it per session. */
  private following:
    | {
        readonly session: Session;
        readonly since: number;
        readonly unkept: TurnMessages | undefined;
        connection: SessionState["connection"];
      }
    | undefined;
  private opening: Promise<Session> | undefined;
  /** The session `opening` resolved to, once it has: the one a reopen replaces when it drops. */
  private opened: Session | undefined;
  private asked = false;
  /**
   * Whether the router took a question in this conversation, or may have: one that timed out or
   * met a router failure may still be answered. The conversation then isn't empty.
   */
  private accepted = false;
  /** Questions on their way to the router, any of which it may yet take. */
  private sending = 0;
  private closed = false;

  constructor({ sessionId, open, pageSize = AGENT_CHAT_PAGE_SIZE, release }: AgentChatOptions) {
    this.sessionId = sessionId;
    this.openSession = open;
    this.pageSize = pageSize;
    this.release = release;
    this.state = new StateStore<AgentChatState<M>>(Object.freeze({
      messages: [],
      hasOlderMessages: false,
      isLoaded: sessionId === undefined,
      reasoning: this.thought,
      failure: undefined,
      session: undefined,
      activity: undefined,
      isUsed: false,
    }));
    // Whichever session the conversation is held in, from when it is given one.
    this.stopFollowingSession = this.subscribeToSession(followed, () => this.sessionChanged());
  }

  /** The conversation's session id: the one it was opened with, or the one asking created. */
  get id(): string | undefined {
    return this.state.getLatestValue().session?.id ?? this.sessionId;
  }

  /**
   * The thinking of reasoning step `stepId` of reply `messageId` so far, in full, or undefined
   * before any of it arrived: `state.reasoning`, read for one step. A stored step only keeps
   * its opening.
   */
  reasoningText(messageId: string, stepId: string): string | undefined {
    // Read from what has arrived, which `state` publishes with the messages it updated.
    return this.thought[messageId]?.[stepId]?.text;
  }

  /**
   * Follows a part of the session's state, through every session the conversation is held in:
   * `handler` is told at once of what `selector` picks of the session there is, again when one
   * of those values changes, and afresh when the conversation moves to another session, as
   * after a drop the first did not come back from. Nothing is told while there is no session.
   * Returns what stops it.
   *
   * ```ts
   * chat.subscribeToSession(({ connection }) => ({ connection }), ({ connection }) => banner(connection));
   * ```
   */
  subscribeToSession<O extends Readonly<Record<string, unknown>> | readonly unknown[]>(
    selector: (state: SessionState) => O,
    handler: (selected: O, previous: O | undefined) => void,
  ): () => void {
    let stop: (() => void) | undefined;
    const stopChat = this.state.subscribeWithSelector(heldIn, ({ session }) => {
      stop?.();
      stop = session?.state.subscribeWithSelector(selector, handler);
    });
    return () => {
      stopChat();
      stop?.();
    };
  }

  /** Publishes the conversation with `patch` applied, as one frozen value, unless nothing in it moved. */
  private change(patch: Partial<AgentChatState<M>>): void {
    publishChanged(this.state, { ...this.state.getLatestValue(), ...patch });
  }

  /** Whether `close` was called. A closed chat is never used again: make a new one. */
  get isClosed(): boolean {
    return this.closed;
  }

  /**
   * Opens the session ahead of the first question, such as while the person writes it: opening
   * takes seconds. A new conversation's session opened this way and never asked anything is
   * deleted on `close`.
   */
  async prepare(): Promise<void> {
    await this.session();
  }

  /**
   * The conversation's session, opened the first time it is needed. A new conversation is created
   * then, and its channel followed. A session whose socket dropped is carried on in a new one.
   * Rejects when it can't open, to be asked again.
   */
  session(): Promise<Session> {
    if (this.closed) {
      return Promise.reject(new ConversationClosedError());
    }
    // Only the session the last opening gave counts as dropped: the state still holds it while
    // its replacement opens, and everybody asking meanwhile waits on that one rather than each
    // opening another, whose socket nobody would follow or close.
    if (this.opened && !isLive(this.opened.state.getLatestValue())) {
      this.opened = undefined;
      this.opening = undefined;
    }
    if (!this.opening) {
      const opening: Promise<Session> = this.open().then(
        (session) => {
          if (this.opening === opening) {
            this.opened = session;
          }
          return session;
        },
        (error: unknown) => {
          if (this.opening === opening) {
            this.opening = undefined;
            this.failedToOpen(error);
          }
          throw error;
        },
      );
      this.opening = opening;
    }
    return this.opening;
  }

  /** Whether this chat opened its channel itself, through `session.chat()`, rather than being handed it. */
  private chatOpened = false;

  /**
   * Follows a channel the conversation is kept in before its session opens, such as one from a
   * list of conversations, so its messages show while the session comes back. The session's own
   * channel is followed when it opens, if none is.
   */
  async follow(channel: unknown): Promise<void> {
    if (this.reader || this.closed) {
      return;
    }
    const reader = readerFor(channel, this.pageSize, {
      messages: (messages, hasOlderMessages) => {
        this.rawMessages = messages as readonly M[];
        this.change({
          messages: this.liveUI.overlay(this.rawMessages),
          hasOlderMessages,
          failure: undefined,
          // The thinking of an update the messages carry, in the same value as they are.
          reasoning: this.thought,
          // Messages this client read before show at once, while the latest page loads.
          ...(messages.length > 0 ? { isLoaded: true } : {}),
        });
      },
      updated: (message) => {
        // Published with the messages the update changes, which stream-chat 9 hands over right
        // after; on its own only when they do not follow, as stream-chat 10's paginator may not.
        if (this.think(message)) {
          queueMicrotask(() => this.change({ reasoning: this.thought }));
        }
      },
      failed: (error) => this.change({ failure: failureOf("load", error) }),
    });
    this.reader = reader;
    this.channel = channel;
    try {
      await reader.start();
    } catch (error) {
      reader.stop();
      this.reader = undefined;
      this.channel = undefined;
      throw error;
    }
    if (!this.closed) {
      this.change({ isLoaded: true });
    }
  }

  /**
   * Asks the agent. Resolves once the router has the question: the question and its reply arrive
   * in `messages`. Rejects when it couldn't be asked. A new conversation whose first question
   * never reached the router isn't left in the list.
   */
  async send(text: string, options: AgentChatSendOptions = {}): Promise<void> {
    // A session that can't open was never asked anything, and stays unasked.
    const session = await this.use();
    this.sending += 1;
    try {
      await session.responses.create(text, responseOptions(options));
      this.accepted = true;
    } catch (error) {
      this.sending -= 1;
      // A question that may have reached the router keeps its session, now and after a later
      // question is refused: the router may be answering it, and asking again under the same
      // request id is answered once, there.
      if (mayHaveReachedRouter(error)) {
        this.accepted = true;
      } else {
        await this.discardUnusedSession();
      }
      throw error;
    }
    this.sending -= 1;
  }

  /**
   * The session, opened if it isn't, with the conversation counted as used, as asking does: for a
   * conversation used some other way, such as talking to the agent on the session's call. A used
   * conversation joins a list of conversations (`isUsed`), and isn't deleted on `close`.
   */
  async use(): Promise<Session> {
    const session = await this.session();
    this.asked = true;
    if (!this.state.getLatestValue().isUsed) {
      this.change({ isUsed: true });
    }
    return session;
  }

  /** Stops the reply in flight. What was written so far stays. */
  async stop(): Promise<void> {
    // A new conversation that was never opened has nothing to stop.
    if (this.sessionId === undefined && !this.opening) {
      return;
    }
    const session = await this.session();
    await session.interrupt();
  }

  /**
   * Answers a tool call the conversation shows waiting for the person, such as an approval card's
   * Allow or Not now. The call is read from the loaded messages, so one asked before the session
   * was opened here, after a restart or on another device, is answered too. Only a reply the
   * agent wrote counts: anybody else in the channel can post a message carrying a step, and its
   * arguments would otherwise reach a tool here. Rejects when neither the session nor a loaded
   * message has the call waiting, so the card can offer to try again, and with
   * `ToolCallNotYoursError` when the call waits for somebody else, whose it is to answer.
   */
  async decide(toolCallId: string, answer: { allowed: boolean; summary?: string }): Promise<void> {
    const session = await this.session();
    const shown = callShown(this.state.getLatestValue().messages, toolCallId, session.state.getLatestValue().session.agent_id);
    // Whether the session asks is read off the session as it is, not its published state.
    if (!shown.call && !session.asks(toolCallId)) {
      throw new ToolCallNotShownError(toolCallId);
    }
    session.decide(toolCallId, { ...answer, ...shown });
  }

  /** Loads the messages before the oldest one loaded. Rejects when they couldn't load. */
  async loadOlderMessages(): Promise<void> {
    if (!this.state.getLatestValue().hasOlderMessages) {
      return;
    }
    await this.reader?.loadOlder(this.state.getLatestValue().messages);
  }

  /**
   * Reads the channel's latest messages again, for messages its socket may not have brought.
   * Rejects when they couldn't be read.
   */
  async readLatest(): Promise<void> {
    await this.reader?.readLatest();
  }

  /**
   * Stops following the channel and lets the session go, which is what a chat screen unmounting
   * does: a new conversation's that nothing was asked in is deleted, so it isn't listed; one kept
   * in Stream Chat is let go of (`Session.detach`), so it goes on for the person's other pages
   * and devices, and the router ends it once nobody watches; an incognito one, which nothing
   * can come back to, and one on a call, which the router keeps going while voice is on, are
   * ended. Safe to call twice.
   */
  async close(): Promise<void> {
    if (this.closed) {
      return;
    }
    this.closed = true;
    this.reader?.stop();
    this.stopFollowingSession();
    for (const stop of this.stops.splice(0)) {
      stop();
    }
    const opened = await this.opening?.catch(() => undefined);
    if (!opened) {
      return;
    }
    const unused = this.sessionId === undefined && !this.asked;
    // One this client put on a call is ended too: the router keeps a call going for as long as it
    // is on, watched or not, so letting go of it would leave the agent on the line. A call another
    // device started is that device's to end: this one only lets go.
    const onOurCall = opened.voice.startedHere && opened.state.getLatestValue().isOnCall;
    const letGo = opened.conversationId && !onOurCall;
    await letGoQuietly(
      opened,
      this.release
        ? onOurCall
          ? opened.close()
          : this.release(opened, true, this.sessionId === undefined)
        : unused
          ? opened.delete()
          : letGo
            ? opened.detach()
            : opened.close(),
    );
  }

  /**
   * Deletes the session a new conversation was given when the question that created it failed
   * before anything was written, so the router doesn't list an empty conversation. The next
   * question creates another. Not while the router took another question, or may yet: its
   * channel can lag behind, so an empty one does not say the conversation is.
   */
  private async discardUnusedSession(): Promise<void> {
    const { messages, session } = this.state.getLatestValue();
    // With `release`, the session is kept: whoever opened it decides what becomes of it.
    if (this.release || this.sessionId !== undefined || !session || messages.length > 0 || this.accepted || this.sending > 0) {
      return;
    }
    this.asked = false;
    this.opening = undefined;
    this.opened = undefined;
    // The next question creates another conversation, in a channel of its own.
    this.reader?.stop();
    this.reader = undefined;
    this.channel = undefined;
    this.rawMessages = [];
    this.change({
      session: undefined,
      isUsed: false,
      activity: undefined,
      messages: [],
      hasOlderMessages: false,
    });
    await letGoQuietly(session, session.delete());
  }

  /**
   * Says why a conversation still waiting for its first page has none coming, so a page stops
   * showing it loading. A new conversation, or one already shown, has nothing to wait for: the
   * question that needed the session rejects with why instead.
   */
  private failedToOpen(error: unknown): void {
    if (this.closed || this.state.getLatestValue().isLoaded) {
      return;
    }
    this.change({ isLoaded: true, failure: failureOf("open", error) });
  }

  /**
   * Takes the window of thinking `message` carries into `thought`. Whether it brought anything
   * new: `thought` is then a new object, to publish.
   */
  private think(message: object & { readonly id: string }): boolean {
    const window = reasoningWindowOf(message);
    const steps = this.thought[message.id];
    const merged = window && mergeReasoning(steps?.[window.id], window.offset, window.text);
    if (!window || !merged) {
      return false;
    }
    this.thought = Object.freeze({ ...this.thought, [message.id]: Object.freeze({ ...steps, [window.id]: merged }) });
    return true;
  }

  private async open(): Promise<Session> {
    const opened = this.id;
    const session = await this.openSession(opened);
    if (this.closed) {
      // The person moved on while it opened. A conversation created for them was never used,
      // and one carried on goes on for whoever else is in it.
      await letGoQuietly(session, this.letGo(session, opened, true));
      throw new ConversationClosedError();
    }
    // An incognito session keeps no channel: its messages are made from its socket instead.
    if (!this.reader && session.conversationId) {
      try {
        const { channel } = await session.chat();
        await this.follow(channel);
        this.chatOpened = true;
      } catch (error) {
        // A session whose conversation can't be read is no use here; let go of it, to open again.
        await letGoQuietly(session, this.letGo(session, opened, false));
        throw error;
      }
    } else if (session.conversationId && this.chatOpened) {
      // The channel is followed already, opened on a session before this one. Opening it on this
      // session too is what has the channel's stop button stop this one's reply rather than the
      // dropped one's; it is the same channel, on the client's one Stream Chat. One the app
      // handed to `follow` may be on a Stream Chat of its own, which this would not reach, so it
      // is left alone. The conversation reads without it, so it opens without it too.
      const reopened = await session.chat().catch(() => undefined);
      if (reopened && reopened.channel !== this.channel) {
        // Another object for the channel: on another Stream Chat client, as after a sign-out
        // disconnected the one it was read on. That one says nothing more, so this one is read.
        this.reader?.stop();
        this.reader = undefined;
        this.channel = undefined;
        try {
          await this.follow(reopened.channel);
        } catch (error) {
          await letGoQuietly(session, this.letGo(session, opened, false));
          throw error;
        }
      }
    }
    if (this.closed) {
      // Closed while its channel opened: nothing more is asked of it here.
      await letGoQuietly(session, this.letGo(session, opened, true));
      throw new ConversationClosedError();
    }
    // What a regenerate, an edit or an activation hides leaves the channel shown here as the
    // request is answered, whoever opened it. Let go of with the session.
    if (this.channel !== undefined) {
      session.prunes(this.channel);
    }
    // An incognito conversation's messages are its session's, so they are in once it opens.
    this.change(session.conversationId ? { session } : { session, isLoaded: true, failure: undefined });
    return session;
  }

  /**
   * Lets go of `session`, which opening `opened` gave and the chat has no use for, `done` with it
   * or because only its channel could not be read: deleted when it is a new conversation,
   * detached when it carries one on, or as `release` says.
   */
  private letGo(session: Session, opened: string | undefined, done: boolean): Promise<void> {
    if (this.release) {
      return this.release(session, done, opened === undefined);
    }
    return opened === undefined ? session.delete() : session.detach();
  }

  /** Follows what the agent is doing, from the session's state. */
  /**
   * Follows what the agent is doing in the session the conversation is held in, whichever that
   * is now: told by `subscribeToSession` of the session there is, and of each change to it.
   */
  private sessionChanged(): void {
    const session = this.state.getLatestValue().session;
    if (!session) {
      return;
    }
    const state = session.state.getLatestValue();
    if (this.following?.session !== session) {
      this.following = {
        session,
        // A failure reported before this session was followed belongs to an earlier one.
        since: state.failure?.at ?? 0,
        unkept: session.conversationId
          ? undefined
          : // A waiting call is shown to the person signed in, as a kept reply's step is: the
            // session's own user_id is the name the agent joined the call as.
            new TurnMessages(session.openedAs || state.session.user_id, (message) => void this.think(message)),
        connection: state.connection,
      };
    }
    const following = this.following;
    const current = this.state.getLatestValue();
    const activity = activityOf(state, following.since);
    const activityChanged = !sameActivity(activity, current.activity);
    let shown: readonly M[] | undefined;
    if (following.unkept) {
      shown = following.unkept.messages(state) as unknown as readonly M[];
    } else {
      const uiChanged = this.liveUI.observeTurns(state.turns);
      shown = uiChanged && this.rawMessages.length > 0 ? this.liveUI.overlay(this.rawMessages) : undefined;
    }
    const messages = shown && !sameMessages(shown, current.messages) ? shown : undefined;
    // An incognito reply's thinking is read out of its turns as its message is made.
    const thought = this.thought !== current.reasoning;
    if (activityChanged || messages || thought) {
      this.change({
        ...(activityChanged ? { activity } : {}),
        ...(messages ? { messages } : {}),
        ...(thought ? { reasoning: this.thought } : {}),
      });
    }
    const moved = state.connection !== following.connection;
    following.connection = state.connection;
    // Back without all it missed: what the channel's own socket did not bring is read again.
    if (moved && state.connection.kind === "connected" && state.connection.resumed?.complete === false) {
      this.reader?.readLatest().catch((error: unknown) => {
        if (!this.closed) {
          this.change({ failure: failureOf("load", error) });
        }
      });
    }
  }

}

/** Which session a conversation is held in. */
const heldIn = <M extends AgentChatMessage>({ session }: AgentChatState<M>) => ({ session });

/** Why a conversation couldn't be shown, saying which part of showing it failed. */
function failureOf(kind: AgentChatFailure["kind"], cause: unknown): AgentChatFailure {
  const error = cause instanceof Error ? cause : new Error(String(cause));
  // An error of its own, so the one the caller is also thrown is left as it was.
  return Object.assign(new Error(error.message, { cause: error }), { kind });
}

/** What a conversation reads of its session's state. */
const followed = ({ turns, toolCalls, approvals, activity, failure, connection }: SessionState) => ({
  turns,
  toolCalls,
  approvals,
  activity,
  failure,
  connection,
});

/** The failures of a written conversation's reply. A call's speech failures are not these. */
const REPLY_FAILURES = new Set(["llm", ""]);

function activityOf({ failure, activity }: SessionState, since: number): AgentActivity | undefined {
  if (failure && failure.at > since && REPLY_FAILURES.has(failure.context)) {
    return { kind: "failed", context: failure.context };
  }
  if (activity.kind === "responding") {
    return { kind: "thinking" };
  }
  if (activity.kind === "working") {
    return { kind: "working", skills: activity.skills };
  }
  return undefined;
}

/** Whether two lists hold the same messages in the same order, so there is nothing to show afresh. */
function sameMessages(a: readonly object[], b: readonly object[]): boolean {
  return a === b || (a.length === b.length && a.every((message, index) => message === b[index]));
}

function sameActivity(a: AgentActivity | undefined, b: AgentActivity | undefined): boolean {
  if (a === undefined || b === undefined || a.kind !== b.kind) {
    return a === b;
  }
  if (a.kind === "working" && b.kind === "working") {
    return a.skills.length === b.skills.length && a.skills.every((skill, index) => skill === b.skills[index]);
  }
  if (a.kind === "failed" && b.kind === "failed") {
    return a.context === b.context;
  }
  return true;
}

/**
 * A tool call as a reply shows it waiting for the person: its `ai_tool_call` step, and the
 * request and turn the router wrote the reply for (`support_runtime`). Nothing when no loaded
 * message shows the call waiting, such as once it was answered.
 *
 * Only a message the agent wrote, `agentId`, is read, as the router reads a turn of the agent's
 * (`readsAsWritten`): a channel can hold other people, and a step one of them posted would run a
 * tool here with arguments they chose.
 */
function callShown(
  messages: readonly AgentChatMessage[],
  id: string,
  agentId: string | undefined,
): Pick<ToolDecision, "call"> {
  if (!agentId) {
    return {};
  }
  for (const message of messages) {
    if (!writtenByAgent(message, agentId)) {
      continue;
    }
    const attachments = messageField(message, "attachments");
    // An attachment's own fields are under its `custom` in stream-chat 10, as a message's are.
    const step = (Array.isArray(attachments) ? (attachments as unknown[]) : []).find(
      (part): part is object =>
        typeof part === "object" &&
        part !== null &&
        messageField(part, "type") === "ai_tool_call" &&
        messageField(part, "id") === id,
    );
    const name = step && messageField(step, "name");
    if (!step || typeof name !== "string" || messageField(step, "status") !== "awaiting_approval") {
      continue;
    }
    const runtime = messageField(message, "support_runtime") as Record<string, unknown> | undefined;
    const requestId = runtime?.["command_id"];
    const turnId = runtime?.["turn_id"];
    // Kept as JSON on the step, and left off one too long to show.
    const args = messageField(step, "arguments");
    const target = messageField(step, "target_user_id");
    return {
      call: {
        name,
        ...(args === undefined ? {} : { arguments: typeof args === "string" ? args : JSON.stringify(args) }),
        ...(typeof target === "string" && target ? { targetUserId: target } : {}),
        ...(typeof requestId === "string" && requestId ? { requestId } : {}),
        ...(typeof turnId === "string" && turnId ? { turnId } : {}),
      },
    };
  }
  return {};
}

function responseOptions({ images, audio, reasoningEffort, uiAction, requestId }: AgentChatSendOptions): CreateResponseOptions {
  return {
    ...(images && images.length > 0 ? { images } : {}),
    ...(audio ? { audio } : {}),
    ...(reasoningEffort ? { reasoningEffort } : {}),
    ...(uiAction ? { uiAction } : {}),
    ...(requestId ? { requestId } : {}),
  };
}

// Reading a channel, in stream-chat 9 or 10.

interface ReaderEvents {
  /** The channel's messages, oldest first, each time they change. */
  messages(messages: readonly AgentChatMessage[], hasOlderMessages: boolean): void;
  /** A live update of a message, which may carry more of a reply's thinking. */
  updated(message: AgentChatMessage): void;
  /** Reading the channel again failed, outside any call that could reject with it. */
  failed(error: Error): void;
}

interface ChannelReader {
  start(): Promise<void>;
  loadOlder(loaded: readonly AgentChatMessage[]): Promise<void>;
  /** Reads the latest page again, into `messages`. */
  readLatest(): Promise<void>;
  stop(): void;
}

interface Subscription {
  unsubscribe(): void;
}

interface ChatEvent {
  readonly type: string;
  readonly message?: AgentChatMessage;
  readonly online?: boolean;
}

/** What this module reads of a stream-chat 10 channel. */
interface ChannelV10 {
  readonly messagePaginator: {
    pageSize: number;
    readonly hasMoreTail: boolean;
    readonly lastQueryError?: Error;
    readonly state: {
      subscribeWithSelector<O extends Readonly<Record<string, unknown>>>(
        selector: (value: { items?: readonly AgentChatMessage[] | undefined; hasMoreTail: boolean }) => O,
        handler: (value: O) => void,
      ): () => void;
    };
    toTail(): Promise<unknown>;
  };
  on(type: string, handler: (event: ChatEvent) => void): Subscription;
  activate(): () => void;
  watch(options: { messages: { limit: number } }): Promise<unknown>;
  reload(): Promise<unknown>;
}

/** What this module reads of a stream-chat 9 channel. */
interface ChannelV9 {
  readonly state: { readonly messages: readonly AgentChatMessage[] };
  on(handler: (event: ChatEvent) => void): Subscription;
  query(options: { messages: { id_lt: string; limit: number } }): Promise<{ messages: readonly unknown[] }>;
  watch(options: { messages: { limit: number } }): Promise<{ messages?: readonly unknown[] }>;
  getClient(): { on(type: string, handler: (event: ChatEvent) => void): Subscription };
}

function readerFor(channel: unknown, pageSize: number, events: ReaderEvents): ChannelReader {
  if (typeof channel !== "object" || channel === null) {
    throw new TypeError("Expected a Stream Chat channel");
  }
  return "messagePaginator" in channel
    ? readerV10(channel as ChannelV10, pageSize, events)
    : readerV9(channel as ChannelV9, pageSize, events);
}

/** stream-chat 10: the messages are the channel's paginator's, which keeps them current. */
function readerV10(channel: ChannelV10, pageSize: number, events: ReaderEvents): ChannelReader {
  const stops: (() => void)[] = [];
  return {
    async start() {
      const paginator = channel.messagePaginator;
      paginator.pageSize = pageSize;
      stops.push(
        paginator.state.subscribeWithSelector(
          ({ items, hasMoreTail }) => ({ items, hasMoreTail }),
          ({ items, hasMoreTail }) => events.messages([...(items ?? [])], hasMoreTail),
        ),
      );
      // Every update rather than the list kept for us: each live update carries its own window of
      // a reply's thinking, and the list folds them into one.
      const updates = channel.on("message.updated", (event) => {
        if (event.message) {
          events.updated(event.message);
        }
      });
      stops.push(() => updates.unsubscribe());
      // On screen, so it is loaded again after a reconnect: a channel that is only watched is not.
      stops.push(channel.activate());
      await channel.watch({ messages: { limit: pageSize } });
    },
    async loadOlder() {
      const paginator = channel.messagePaginator;
      if (!paginator.hasMoreTail) {
        return;
      }
      await paginator.toTail();
      if (paginator.lastQueryError) {
        throw paginator.lastQueryError;
      }
    },
    async readLatest() {
      // 10's query places no messages; reload pages them in again.
      await channel.reload();
    },
    stop() {
      for (const stop of stops.splice(0)) {
        stop();
      }
    },
  };
}

/** stream-chat 9: the messages are `channel.state.messages`, read again on each change. */
function readerV9(channel: ChannelV9, pageSize: number, events: ReaderEvents): ChannelReader {
  const stops: (() => void)[] = [];
  let hasOlderMessages = false;
  let stopped = false;
  const publish = () => events.messages([...channel.state.messages], hasOlderMessages);
  const watchLatest = async () => {
    const watched = await channel.watch({ messages: { limit: pageSize } });
    if (stopped) {
      return;
    }
    hasOlderMessages = (watched.messages?.length ?? 0) >= pageSize;
    publish();
  };
  return {
    async start() {
      const subscription = channel.on((event) => {
        if (event.type === "message.updated" && event.message) {
          events.updated(event.message);
        }
        // A rewind is pruned from the state before the channel's listeners run (see followRewinds).
        if (
          event.type === "message.new" ||
          event.type === "message.updated" ||
          event.type === "message.deleted" ||
          event.type === "channel.rewound" ||
          event.type === "notification.channel_rewound"
        ) {
          publish();
        }
      });
      stops.push(() => subscription.unsubscribe());
      // Dropped by a rewind of this device's, which the channel says nothing of.
      stops.push(onPruned(channel, publish));
      const reconnected = channel.getClient().on("connection.changed", (event) => {
        if (event.online) {
          watchLatest().catch((error: unknown) => {
            if (!stopped) {
              events.failed(error instanceof Error ? error : new Error(String(error)));
            }
          });
        }
      });
      stops.push(() => reconnected.unsubscribe());
      // A channel this client read before shows what it had at once, while the latest page loads.
      if (channel.state.messages.length > 0) {
        publish();
      }
      await watchLatest();
    },
    async loadOlder(loaded) {
      const oldest = loaded[0]?.id;
      if (!oldest) {
        return;
      }
      const page = await channel.query({ messages: { id_lt: oldest, limit: pageSize } });
      if (stopped) {
        return;
      }
      hasOlderMessages = page.messages.length >= pageSize;
      publish();
    },
    readLatest: watchLatest,
    stop() {
      stopped = true;
      for (const stop of stops.splice(0)) {
        stop();
      }
    },
  };
}

/**
 * Whether a failed question may have reached the router: it never got an answer (status 0), or
 * the router failed while handling it (5xx). A refusal (4xx) wrote nothing, and nor did a
 * failure before anything was sent.
 */
function mayHaveReachedRouter(error: unknown): boolean {
  return error instanceof RouterError && (error.status === 0 || error.status >= 500);
}


const logger = agentsLoggerSystem.getLogger("agents:session");

/**
 * Waits for `session` to be let go of, as `letGo` does it, writing what failed to the log rather
 * than throwing it: nobody waits to hear of it, and the router's own timeout ends a session left
 * running. A 404 is a session already gone, which is what letting go of it wanted.
 */
async function letGoQuietly(session: Session, letGo: Promise<void>): Promise<void> {
  try {
    await letGo;
  } catch (cause) {
    if (!(cause instanceof RouterError && cause.status === 404)) {
      logger
        .withExtraTags(session.id)
        .warn(`the session was let go of, but the router could not be told to stop it (${described(cause)})`);
    }
  }
}
