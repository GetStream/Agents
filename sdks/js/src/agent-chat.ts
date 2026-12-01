import type { Turn } from "./conversation.js";
import { ConversationClosedError, RouterError, ToolCallNotShownError, reportListenerError } from "./errors/index.js";
import { LiveUI } from "./live-ui.js";
import { LiveReasoning } from "./reasoning.js";
import type { CreateResponseOptions, ImageSource, UIAction } from "./responses.js";
import { messageField } from "./message-field.js";
import type { ConnectionState } from "./reconnect.js";
import type { Session, ToolDecision } from "./session.js";
import { TurnMessages } from "./turn-messages.js";

/** How many messages are read at a time, unless `pageSize` says otherwise. */
export const AGENT_CHAT_PAGE_SIZE = 30;

/**
 * A value to follow, in the shape of `StateStore` from `@stream-io/state-store`, which the AI
 * components' `useStateStore(store, selector)` reads. Its own here, since this package has no
 * runtime dependencies: `subscribe` calls the handler at once, and `subscribeWithSelector` calls
 * it again only when one of the values the selector picks changed.
 *
 * `getLatestValue` and `subscribe` are bound, so a page can hand them to `useSyncExternalStore`
 * as they are.
 */
export class AgentChatStore<T extends Readonly<Record<string, unknown>>> {
  private value: T;
  private readonly handlers = new Set<(value: T, previous: T | undefined) => void>();

  constructor(value: T) {
    this.value = value;
  }

  readonly getLatestValue = (): T => this.value;

  /**
   * Tells each handler of `value`. A handler that throws is reported rather than thrown again,
   * so the handlers after it still hear and the code that set the value, such as stream-chat's
   * event dispatch, carries on. A handler that sets another value tells every handler of that
   * one itself, so the handlers left are not then handed this older one after it.
   */
  next(value: T): void {
    if (Object.is(value, this.value)) {
      return;
    }
    const previous = this.value;
    this.value = value;
    for (const handler of [...this.handlers]) {
      try {
        handler(value, previous);
      } catch (cause) {
        reportListenerError(cause);
      }
      if (this.value !== value) {
        return;
      }
    }
  }

  readonly partialNext = (partial: Partial<T>): void => this.next({ ...this.value, ...partial });

  readonly subscribe = (handler: (value: T, previous: T | undefined) => void): (() => void) => {
    handler(this.value, undefined);
    this.handlers.add(handler);
    return () => {
      this.handlers.delete(handler);
    };
  };

  readonly subscribeWithSelector = <O extends Readonly<Record<string, unknown>> | readonly unknown[]>(
    selector: (value: T) => O,
    handler: (selected: O, previous: O | undefined) => void,
  ): (() => void) => {
    let selected: O | undefined;
    return this.subscribe((value) => {
      const next = selector(value);
      if (selected !== undefined && sameSelection(selected, next)) {
        return;
      }
      const previous = selected;
      selected = next;
      handler(next, previous);
    });
  };
}

/** Whether two selections hold the same values, counting keys too: one that shrank changed. */
function sameSelection(a: object, b: object): boolean {
  const before = a as Record<string, unknown>;
  const after = b as Record<string, unknown>;
  const keys = Object.keys(after);
  return keys.length === Object.keys(before).length && keys.every((key) => Object.is(before[key], after[key]));
}

/**
 * Opens a conversation's session: carries on `sessionId`, or starts a new conversation without
 * one. Usually `sessions.resume(id, { tools })` or `sessions.create({ tools, … })`.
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

export interface AgentChatState<M extends AgentChatMessage = AgentChatMessage> extends Record<string, unknown> {
  /** The channel's messages, oldest first. */
  readonly messages: readonly M[];
  /** Whether the channel holds messages older than those loaded. */
  readonly hasOlderMessages: boolean;
  /**
   * Whether the first page of messages is in, or there is none to wait for: a new conversation,
   * an incognito one once its session opens, and one whose session couldn't open, which `failure`
   * then says why of.
   */
  readonly isLoaded: boolean;
  /** Bumped each time more of a reply's live thinking arrives, which `reasoning` holds. */
  readonly reasoningVersion: number;
  /** The message whose live thinking arrived last, which is the one to show afresh. */
  readonly reasoningMessageId: string | undefined;
  /**
   * Why the conversation couldn't be read, or undefined: its session couldn't open before its first
   * page was in, or the channel couldn't be read again after the connection came back. The
   * messages are as they were until it reads again, which asking for the session again tries.
   */
  readonly failure: Error | undefined;
  /** The session the conversation is held in, once something needed it. */
  readonly session: Session | undefined;
  /** What the agent is doing, or undefined. */
  readonly activity: AgentActivity | undefined;
  /**
   * Where the session's socket is, for a banner: `reconnecting` or `offline` while it comes back
   * after a drop, `disconnected` once it could not, after which the next question carries the
   * conversation on in a new session. Undefined until a session opens.
   */
  readonly connection: ConnectionState | undefined;
  /**
   * The conversation's session id once something was asked in it. A new conversation joins a
   * list of conversations then, and not before.
   */
  readonly usedSessionId: string | undefined;
}

export interface AgentChatOptions {
  /** The conversation to carry on, or undefined for a new one. */
  sessionId?: string | undefined;
  /** Opens the session, the first time something needs it. */
  open: OpenAgentSession;
  /** How many messages are read at a time. */
  pageSize?: number;
}

/** What `send` takes besides the text. */
export interface AgentChatSendOptions {
  images?: ImageSource[];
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
  /** Each reply's thinking in full, from its live updates. A stored step only keeps its opening. */
  readonly reasoning = new LiveReasoning();

  /** Fast-lane 0ms WebSocket UI updates overlaid ahead of Stream Chat's 150ms ephemeral tick. */
  readonly liveUI = new LiveUI();

  /** The conversation, to follow with `useStateStore` or `subscribe`. */
  readonly state: AgentChatStore<AgentChatState<M>>;

  private readonly sessionId: string | undefined;
  private readonly openSession: OpenAgentSession;
  private readonly pageSize: number;
  private reader: ChannelReader | undefined;
  private rawMessages: readonly M[] = [];
  private readonly stops: (() => void)[] = [];
  private stopFollowingSession: (() => void) | undefined;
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

  constructor({ sessionId, open, pageSize = AGENT_CHAT_PAGE_SIZE }: AgentChatOptions) {
    this.sessionId = sessionId;
    this.openSession = open;
    this.pageSize = pageSize;
    this.state = new AgentChatStore<AgentChatState<M>>({
      messages: [],
      hasOlderMessages: false,
      isLoaded: sessionId === undefined,
      reasoningVersion: 0,
      reasoningMessageId: undefined,
      failure: undefined,
      session: undefined,
      activity: undefined,
      connection: undefined,
      usedSessionId: undefined,
    });
  }

  /** The conversation's session id: the one it was opened with, or the one asking created. */
  get id(): string | undefined {
    return this.state.getLatestValue().session?.id ?? this.sessionId;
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
    if (this.opened && !this.opened.live) {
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
        this.state.partialNext({
          messages: this.liveUI.overlay(this.rawMessages),
          hasOlderMessages,
          failure: undefined,
          // Messages this client read before show at once, while the latest page loads.
          ...(messages.length > 0 ? { isLoaded: true } : {}),
        });
      },
      updated: (message) => {
        this.reasoning.read(message);
        this.state.partialNext({
          reasoningVersion: this.state.getLatestValue().reasoningVersion + 1,
          reasoningMessageId: message.id,
        });
      },
      failed: (error) => this.state.partialNext({ failure: error }),
    });
    this.reader = reader;
    try {
      await reader.start();
    } catch (error) {
      reader.stop();
      this.reader = undefined;
      throw error;
    }
    if (!this.closed) {
      this.state.partialNext({ isLoaded: true });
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
   * conversation joins a list of conversations (`usedSessionId`), and isn't deleted on `close`.
   */
  async use(): Promise<Session> {
    const session = await this.session();
    this.asked = true;
    if (this.state.getLatestValue().usedSessionId !== session.id) {
      this.state.partialNext({ usedSessionId: session.id });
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
    const shown = callShown(this.state.getLatestValue().messages, toolCallId, session.created.agent_id);
    if (!shown.call && !session.approvals.some((request) => request.id === toolCallId)) {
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
    this.stopFollowingSession?.();
    for (const stop of this.stops.splice(0)) {
      stop();
    }
    const opened = await this.opening?.catch(() => undefined);
    if (!opened) {
      return;
    }
    const unused = this.sessionId === undefined && !this.asked;
    // One on a call is ended too: the router keeps a call going for as long as it is on, watched
    // or not, so letting go of it would leave the agent on the line.
    const letGo = opened.conversationId && !opened.voice.started;
    await (unused ? opened.delete() : letGo ? opened.detach() : opened.close()).catch(() => undefined);
  }

  /**
   * Deletes the session a new conversation was given when the question that created it failed
   * before anything was written, so the router doesn't list an empty conversation. The next
   * question creates another. Not while the router took another question, or may yet: its
   * channel can lag behind, so an empty one does not say the conversation is.
   */
  private async discardUnusedSession(): Promise<void> {
    const { messages, session } = this.state.getLatestValue();
    if (this.sessionId !== undefined || !session || messages.length > 0 || this.accepted || this.sending > 0) {
      return;
    }
    this.asked = false;
    this.opening = undefined;
    this.opened = undefined;
    this.stopFollowingSession?.();
    this.stopFollowingSession = undefined;
    // The next question creates another conversation, in a channel of its own.
    this.reader?.stop();
    this.reader = undefined;
    this.rawMessages = [];
    this.state.partialNext({
      session: undefined,
      usedSessionId: undefined,
      activity: undefined,
      connection: undefined,
      messages: [],
      hasOlderMessages: false,
    });
    await session.delete().catch(() => undefined);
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
    this.state.partialNext({ isLoaded: true, failure: error instanceof Error ? error : new Error(String(error)) });
  }

  private async open(): Promise<Session> {
    const opened = this.id;
    const session = await this.openSession(opened);
    if (this.closed) {
      // The person moved on while it opened. A conversation created for them was never used,
      // and one carried on goes on for whoever else is in it.
      await (opened === undefined ? session.delete() : session.detach()).catch(() => undefined);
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
        await (opened === undefined ? session.delete() : session.detach()).catch(() => undefined);
        throw error;
      }
    } else if (session.conversationId && this.chatOpened) {
      // The channel is followed already, opened on a session before this one. Opening it on this
      // session too is what has the channel's stop button stop this one's reply rather than the
      // dropped one's; it is the same channel, on the client's one Stream Chat. One the app
      // handed to `follow` may be on a Stream Chat of its own, which this would not reach, so it
      // is left alone. The conversation reads without it, so it opens without it too.
      await session.chat().catch(() => undefined);
    }
    if (this.closed) {
      // Closed while its channel opened: nothing more is asked of it here.
      await (opened === undefined ? session.delete() : session.detach()).catch(() => undefined);
      throw new ConversationClosedError();
    }
    this.followSession(session);
    // An incognito conversation's messages are its session's, so they are in once it opens.
    this.state.partialNext(session.conversationId ? { session } : { session, isLoaded: true, failure: undefined });
    return session;
  }

  /** Follows what the agent is doing, from the session's socket. */
  private followSession(session: Session): void {
    this.stopFollowingSession?.();
    // A failure reported before this session was followed belongs to an earlier one.
    const since = session.conversation.get().failureAt;
    const unkept = session.conversationId ? undefined : new TurnMessages(session.created.user_id, this.reasoning);
    const update = () => {
      const current = this.state.getLatestValue();
      const activity = activityOf(session, since);
      const activityChanged = !sameActivity(activity, current.activity);
      let shown: readonly M[] | undefined;
      if (unkept) {
        shown = unkept.messages(session.conversation.get()) as unknown as readonly M[];
      } else {
        const uiChanged = this.liveUI.observeTurns((session.conversation.get() as { turns?: readonly Turn[] }).turns);
        shown = uiChanged && this.rawMessages.length > 0 ? this.liveUI.overlay(this.rawMessages) : undefined;
      }
      const messages = shown && !sameMessages(shown, current.messages) ? shown : undefined;
      if (activityChanged || messages) {
        this.state.partialNext({
          ...(activityChanged ? { activity } : {}),
          ...(messages ? { messages } : {}),
        });
      }
    };
    const connected = () => {
      const connection = session.connection.get();
      if (connection === this.state.getLatestValue().connection) {
        return;
      }
      this.state.partialNext({ connection });
      // Back without all it missed: what the channel's own socket did not bring is read again.
      if (connection.kind === "connected" && connection.resumed?.complete === false) {
        this.reader?.readLatest().catch((error: unknown) => {
          if (!this.closed) {
            this.state.partialNext({ failure: error instanceof Error ? error : new Error(String(error)) });
          }
        });
      }
    };
    const stopState = session.state.subscribe(update);
    const stopConversation = session.conversation.subscribe(update);
    const stopConnection = session.connection.subscribe(connected);
    this.stopFollowingSession = () => {
      stopState();
      stopConversation();
      stopConnection();
    };
    update();
    connected();
  }
}

/** The failures of a written conversation's reply. A call's speech failures are not these. */
const REPLY_FAILURES = new Set(["llm", ""]);

function activityOf(session: Session, since: number): AgentActivity | undefined {
  const { failure, failureAt, failureContext } = session.conversation.get();
  if (failure && failureAt > since && REPLY_FAILURES.has(failureContext)) {
    return { kind: "failed", context: failureContext };
  }
  const state = session.state.get();
  if (state.kind === "responding") {
    return { kind: "thinking" };
  }
  if (state.kind === "working") {
    return { kind: "working", skills: state.skills };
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
    const author = messageField(message, "user") as { id?: unknown } | undefined;
    if (author?.id !== agentId) {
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

function responseOptions({ images, reasoningEffort, uiAction, requestId }: AgentChatSendOptions): CreateResponseOptions {
  return {
    ...(images && images.length > 0 ? { images } : {}),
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

