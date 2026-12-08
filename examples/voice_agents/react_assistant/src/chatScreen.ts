import type { Session, SessionState, Tools, Turn } from "@stream-io/stream-agents";
import { AgentSessionState, type AgentSessionStateValue } from "@stream-io/stream-agents/chat";
import type { VoiceSession, VoiceState } from "@stream-io/stream-agents/video";
import { useEffect, useRef, useState } from "react";

import { messageOf } from "./errors";
import { RESERVE_TABLE, type Reservation } from "./reserveTable";
import { Store } from "./store";

/** How many messages are read at a time. */
export const PAGE_SIZE = 30;

/** What a screen does with the router, handed in so the screen itself holds no client. */
export interface ChatScreenDeps {
  /**
   * Carries on the conversation `sessionId` names, or starts one for undefined. One carried on is
   * handed back unstarted (`attach` with `start: false`), so its channel shows while the router
   * carries it on.
   */
  open(sessionId: string | undefined): Promise<Session>;
  /** Opens a connector's sign-in, and says whether the person signed in. */
  signIn(url: string): Promise<boolean>;
  /** The call of a session whose voice is on. */
  voiceOf(session: Session): VoiceSession;
  /** Whether the chat's sessions keep nothing: no channel, no list, nothing remembered. */
  incognito?: boolean;
}

export interface ChatScreenSnapshot {
  /** Why giving the session a card's tool, or taking it back, failed, or talking could not start, or undefined. */
  readonly failure: string | undefined;
  /** Whether voice mode is up, over the chat. */
  readonly isVoiceShown: boolean;
  /** The call in voice mode, once voice has started on the session. */
  readonly voice: VoiceSession | undefined;
  /** Why voice mode could not start, or undefined. Why the call or the camera failed, `VoiceView` says. */
  readonly voiceFailure: string | undefined;
  /**
   * The conversation's turns when voice started, whose UI the chat showed already, or undefined
   * until voice has started. The call shows only the UI of what is said on it.
   */
  readonly turnsBeforeCall: ReadonlySet<string> | undefined;
  /** The conversation's session, once it is open. */
  readonly session: Session | undefined;
  /** The tables the seat selectors' tool reserved in this conversation, in the order they were. */
  readonly reservations: readonly Reservation[];
}

/** What a screen is opened for, and what it tells the app. */
export interface ChatScreenOpening {
  /** The conversation to carry on, or undefined for a new one. */
  sessionId: string | undefined;
  deps: ChatScreenDeps;
  /** Says which session a new conversation became, once it is first used. */
  onStarted: (sessionId: string) => void;
}

/**
 * The conversation `sessionId` names, or a new one, once the component has mounted, and left
 * when it unmounts. Undefined until then. Made in an effect and left in its cleanup, so
 * StrictMode's second mount makes a fresh one. What the opening says is read when the screen is
 * made: the app gives each pick a component of its own, so a new conversation getting its id
 * keeps the screen it was started on.
 */
export function useChatScreen(opening: ChatScreenOpening): ChatScreen | undefined {
  const latest = useRef(opening);
  latest.current = opening;
  const [screen, setScreen] = useState<ChatScreen>();
  useEffect(() => {
    const { sessionId, deps, onStarted } = latest.current;
    const made = new ChatScreen(sessionId, deps, onStarted);
    setScreen(made);
    return () => made.leave();
  }, []);
  return screen;
}

/**
 * One conversation on screen: the SDK's `AgentSessionState`, which opens the session, shows its
 * channel and answers its tools' questions and sign-ins, and what is the app's own beside it:
 * voice mode, the tools a card brings, and telling the list about a new conversation once it is
 * used. The counterpart of the Swift app's `AgentChat`.
 *
 * A new conversation has no session until it is written or talked to, and opens one while its
 * first question is written, since that takes seconds. One that was only looked at is deleted when
 * the screen is left. A carried-on conversation shows its channel while the router carries it on.
 */
export class ChatScreen extends Store<ChatScreenSnapshot> {
  /** The conversation: its messages, what the agent is doing, and its session once it has one. */
  readonly state: AgentSessionState;
  /** Whether the chat keeps nothing, so it is never listed and has no versions to branch from. */
  readonly incognito: boolean;
  /** Whether it carries on a conversation from the list, rather than starting a new one. */
  readonly carriesOn: boolean;
  private readonly stops: (() => void)[] = [];
  /**
   * The tools the cards in the conversation brought to its session, by name, with what the card
   * offered that each one is for: a card shown again, such as after scrolling back to it, does
   * not bring its tool twice, and another card's offer replaces it.
   */
  private readonly brought = new Map<string, string>();
  /** The session once something was asked in it or said on its call. A new conversation joins the list then. */
  private usedSessionId: string | undefined;
  private stopVoice: (() => void) | undefined;
  private left = false;

  /**
   * @param sessionId The conversation to carry on, or undefined for a new one.
   * @param onStarted Says which session a new conversation became, once it is first used.
   */
  constructor(
    private readonly sessionId: string | undefined,
    private readonly deps: ChatScreenDeps,
    private readonly onStarted: (sessionId: string) => void,
  ) {
    super({
      failure: undefined,
      isVoiceShown: false,
      voice: undefined,
      voiceFailure: undefined,
      turnsBeforeCall: undefined,
      session: undefined,
      reservations: [],
    });
    this.incognito = deps.incognito === true;
    this.carriesOn = sessionId !== undefined;
    this.state = AgentSessionState.create(() => deps.open(sessionId), {
      // A new conversation opens nothing until it is written or talked to.
      startsImmediately: sessionId !== undefined,
      // A kept conversation goes on for the person's other devices; an incognito one is over.
      closeOnDispose: this.incognito,
      signIn: (url) => deps.signIn(url),
      pageSize: PAGE_SIZE,
    });
    this.stops.push(
      this.state.state.subscribeWithSelector(asked, ({ session, messages }) => {
        if (session !== this.get().session) this.update({ session });
        // Used once the person asked something in it, as soon as the question is on its way.
        if (session && messages.some((message) => message.role === "user")) this.used(session.id);
      }),
    );
  }

  /** Follows what the person is writing, to open a new conversation's session meanwhile. */
  draftChanged(text: string): void {
    if (this.sessionId || !text || this.left || this.get().session) return;
    this.state.open();
  }

  /**
   * The conversation's session, opened if it is not, or again when it could not be: resolves once
   * its socket is open, and rejects with why it could not open.
   */
  open(): Promise<Session> {
    this.state.open();
    return new Promise<Session>((resolve, reject) => {
      let settled = false;
      const stops: (() => void)[] = [];
      const settle = (outcome: () => void) => {
        if (settled) return;
        settled = true;
        outcome();
        // Told at once, while subscribing: let go of once that is over.
        queueMicrotask(() => stops.forEach((stop) => stop()));
      };
      stops.push(
        this.state.state.subscribeWithSelector(connected, ({ connection, session }) => {
          if (this.left) settle(() => reject(new Error("The conversation was left.")));
          else if (connection.kind === "failed") settle(() => reject(connection.cause ?? new Error(connection.message)));
          else if (connection.kind === "ready" && session) settle(() => resolve(session));
        }),
      );
    });
  }

  /** The session, open and counted as used: talked to is used, as asked is. */
  async use(): Promise<Session> {
    const session = await this.open();
    this.used(session.id);
    return session;
  }

  /**
   * Gives the agent a tool a card in the conversation brings, for what the card offers (`offer`,
   * such as its tables), the first time the card shows. A card offering something else, such as
   * a second seat selector or the same one with other tables free, replaces it: the tool is for
   * the latest offer. A card is shown in a reply, so the conversation has its session by then; a
   * carried-on one shows its cards while its socket opens, so this waits for it.
   */
  async bring(name: string, offer: string, tools: Tools): Promise<void> {
    const was = this.brought.get(name);
    if (!this.get().session || was === offer) return;
    this.brought.set(name, offer);
    try {
      const session = await this.open();
      // The session never replaces a tool in place, so that no call runs half under each: the
      // one for the earlier offer is taken back first. The session makes the changes in order.
      if (was !== undefined) await session.removeTool(name);
      await session.addTools(tools);
    } catch (cause) {
      if (this.brought.get(name) === offer) this.brought.delete(name);
      this.update({ failure: messageOf(cause) });
    }
  }

  /** Takes back a tool a card brought, once the card has done what it was for. */
  async withdraw(name: string): Promise<void> {
    if (!this.get().session || !this.brought.delete(name)) return;
    try {
      await (await this.open()).removeTool(name);
    } catch (cause) {
      this.update({ failure: messageOf(cause) });
    }
  }

  /**
   * Keeps the table the seat selector's tool reserved, and takes the tool back: the card has done
   * what it was for. The tool's answer does not wait for that, since the router waits for the
   * call to be answered before it withdraws the tool.
   */
  reserved(reservation: Reservation): void {
    this.update({ reservations: [...this.get().reservations, reservation] });
    void this.withdraw(RESERVE_TABLE);
  }

  /**
   * Switches to voice mode on this conversation, starting a session for a new one.
   *
   * Voice is started on the chat's own session, so the agent joins its call with everything said
   * so far, and what is said on the call is written into the same channel. The session's one
   * socket stays open the whole time and runs this page's tools, on the call too. Voice mode
   * joins the call; the agent leaving it, or the conversation ending, ends voice mode.
   */
  async talk(): Promise<void> {
    if (this.get().isVoiceShown) return;
    this.update({ isVoiceShown: true, voiceFailure: undefined });
    try {
      const session = await this.use();
      await session.voice.start();
      const voice = this.deps.voiceOf(session);
      // By id, not by time: a turn's time is when this page first saw it, so a reopened
      // conversation's earlier turns would pass for the call's. Taken once voice has started, as
      // the Swift app does, which gives those turns time to arrive.
      const turnsBeforeCall = new Set(session.state.getLatestValue().turns.map((turn) => turn.id));
      this.update({ voice, turnsBeforeCall });
      const stops: (() => void)[] = [];
      this.stopVoice = () => {
        for (const stop of stops.splice(0)) stop();
      };
      let over = false;
      // `stopped`: voice is off already, so asking the router to stop it again would only race
      // a start that came after, and could end that call instead.
      const end = (stopped = false) => {
        if (over) return;
        over = true;
        this.close(!stopped);
      };
      // What is followed is let go of with voice mode, or at once when it ended while subscribing.
      const follow = (stop: () => void) => (over ? stop() : void stops.push(stop));
      // The conversation over, or voice stopped, here or on another device, the call is too.
      // Told at once of where it is, so a session that ended while voice started hangs up
      // straight away.
      follow(
        session.state.subscribeWithSelector(connectionOf, ({ connection, isOnCall }) => {
          if (!isOnCall) end(true);
          else if (connection.kind === "disconnected") end();
        }),
      );
      // The agent leaving the call by itself ends voice mode too: the session goes on in writing,
      // and nothing on its socket says the call lost the agent. The agent is the participant the
      // session names as `user_id`, who the router joins the call as (not `agent_id`, the agent's
      // Chat user). Somebody else coming or going says nothing about it: only the agent having
      // been on the call and no longer being on it does.
      let participants: { unsubscribe(): void } | undefined;
      follow(() => participants?.unsubscribe());
      follow(
        voice.state.subscribeWithSelector(callOf, ({ call }) => {
          participants?.unsubscribe();
          participants = undefined;
          if (!call || over) return;
          let joined = false;
          participants = call.state.remoteParticipants$.subscribe((others) => {
            const agent = session.state.getLatestValue().session.user_id;
            const isOn = others.some((each) => each.userId === agent);
            if (isOn) joined = true;
            else if (joined) end();
          });
        }),
      );
    } catch (cause) {
      this.update({ voiceFailure: messageOf(cause) });
    }
  }

  /**
   * Leaves the call and takes the agent off it, which carries the conversation on in writing,
   * and goes back to the chat. Leaving a call the chat's session is on keeps the session.
   */
  hangUp(): void {
    this.close(true);
  }

  /** Goes back to the chat, stopping voice on the session too when `stopVoice`. */
  private close(stopVoice: boolean): void {
    const { voice, session, isVoiceShown } = this.get();
    this.stopVoice?.();
    this.stopVoice = undefined;
    this.update({ isVoiceShown: false, voice: undefined, voiceFailure: undefined, turnsBeforeCall: undefined });
    if (!isVoiceShown) return;
    void (async () => {
      await voice?.leave().catch(() => undefined);
      // The agent had left already, if this fails, which is what stopping voice was for.
      if (stopVoice) await session?.voice.stop().catch(() => undefined);
    })();
  }

  /**
   * Closes the conversation on screen: run when another conversation is picked or the page goes.
   * A kept conversation is let go of, so it goes on for the person's other devices; an incognito
   * one is ended. A new conversation's session that was opened while its first message was
   * written, and never used, is deleted, so it is not left in the list.
   */
  leave(): void {
    if (this.left) return;
    this.hangUp();
    this.left = true;
    for (const stop of this.stops.splice(0)) stop();
    void this.closeState();
  }

  private async closeState(): Promise<void> {
    const unused = this.sessionId === undefined && !this.incognito && this.usedSessionId === undefined;
    // A session being opened is waited for, so a new conversation's is deleted too. Anything
    // else is closed at once, so nothing more is asked of the router.
    if (unused && this.state.state.getLatestValue().connection.kind === "connecting") {
      await new Promise<void>((resolve) => {
        const stop = this.state.state.subscribeWithSelector(connected, ({ connection }) => {
          if (connection.kind === "connecting") return;
          queueMicrotask(() => stop());
          resolve();
        });
      });
    }
    // A question still on its way when it opened is not asked: the state is closed first, so the
    // session has nothing in it and goes too.
    const { session } = this.state.state.getLatestValue();
    await this.state.close();
    if (session && unused) await session.delete().catch(() => undefined);
  }

  /** Counts the conversation as used, which names a new one to the list. */
  private used(sessionId: string): void {
    if (this.usedSessionId !== undefined) return;
    this.usedSessionId = sessionId;
    if (this.sessionId === undefined) this.onStarted(sessionId);
  }
}

/**
 * The newest of the agent's turns said on the call that has UI: none from `before`, the turns
 * there were when voice started, and none at all before it has (`before` undefined).
 */
export function latestCallUITurn(
  turns: readonly Turn[],
  before: ReadonlySet<string> | undefined,
): (Turn & { readonly ui: NonNullable<Turn["ui"]> }) | undefined {
  if (!before) return undefined;
  for (let i = turns.length - 1; i >= 0; i--) {
    const turn = turns[i]!;
    if (before.has(turn.id)) return undefined;
    if (turn.speaker === "agent" && turn.ui) return turn as Turn & { readonly ui: NonNullable<Turn["ui"]> };
  }
  return undefined;
}

/** The session and what was asked in it, for a selector. */
const asked = ({ session, messages }: AgentSessionStateValue) => ({ session, messages });

/** Where the conversation is with its session, for a selector. */
const connected = ({ connection, session }: AgentSessionStateValue) => ({ connection, session });

/** Where a session's socket is, and whether the agent is on its call, for a selector. */
const connectionOf = ({ connection, isOnCall }: SessionState) => ({ connection, isOnCall });

/** The call voice mode joined, for a selector. */
const callOf = ({ call }: VoiceState) => ({ call });
