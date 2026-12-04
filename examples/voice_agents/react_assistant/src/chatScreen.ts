import type { AgentHandle, Session, SessionState, Tools, Turn } from "@stream-io/stream-agents";
import type { AgentChat } from "@stream-io/stream-agents/chat";
import { useAgentConversation, type AgentConversation } from "@stream-io/stream-agents/react";
import type { VoiceSession } from "@stream-io/stream-agents/video";
import { useEffect, useRef, useState } from "react";
import type { LocalMessage } from "stream-chat";
import {
  AIConversationController,
  fromStreamMessage,
  isAIConversationAnswering,
  type AIConversationControllerState,
  type AIToolApprover,
} from "stream-chat-react/ai-components";

import { messageOf } from "./errors";
import { photoSources } from "./photos";
import { RESERVE_TABLE, type Reservation } from "./reserveTable";
import { Store } from "./store";
import { workingLabel } from "./voicePresence";

/** How many messages are read at a time. */
export const PAGE_SIZE = 30;

/** The composer option that asks with a higher reasoning effort. */
export const THINK_HARDER_ID = "think_harder";

/** What a screen does with the router, handed in so the screen itself holds no client. */
export interface ChatScreenDeps {
  /** Carries on the conversation `sessionId` names, or starts one for undefined. */
  open(sessionId: string | undefined): Promise<Session>;
  /**
   * A listed conversation's channel, read without its session so its messages show while the
   * session comes back. The channel, as `type:id`, is passed when the list already said it.
   */
  channel(sessionId: string, conversationId: string | undefined): Promise<unknown>;
  /** Answers the tools that ask first, and signs in a connector's call, for the chat's session. */
  approver(chat: AgentChat<LocalMessage>): AIToolApprover;
  /** The call of a session whose voice is on. */
  voiceOf(session: Session): VoiceSession;
  /** Whether the chat's sessions keep nothing, so there are no earlier versions to branch from. */
  incognito?: boolean;
}

export interface ChatScreenSnapshot {
  /**
   * Why opening the conversation failed, or giving the session a card's tool did, or undefined.
   * Why opening failed is let go of once a session opens, or a question is sent, which opens one
   * again and says for itself why that failed.
   */
  readonly failure: string | undefined;
  /** Whether voice mode is up, over the chat. */
  readonly isVoiceShown: boolean;
  /** The call in voice mode, once it has started. */
  readonly voice: VoiceSession | undefined;
  /** Why voice mode could not start, or why the camera could not, or undefined. */
  readonly voiceFailure: string | undefined;
  /** When voice mode opened, in milliseconds since the epoch: what the agent failed at before is the chat's. */
  readonly voiceOpenedAt: number;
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
  /** The agent the conversation is with. */
  agent: AgentHandle;
  /** The conversation to carry on, or undefined for a new one. */
  sessionId: string | undefined;
  deps: ChatScreenDeps;
  /** Says which session a new conversation became, once it is first used. */
  onStarted: (sessionId: string) => void;
  /**
   * The carried-on conversation's channel, as `type:id`, when the list already said it, which
   * saves looking it up before reading its messages.
   */
  conversationId?: string | undefined;
}

/**
 * The conversation `sessionId` names, or a new one, once the component has mounted: the SDK's
 * `useAgentConversation` makes its chat and controller, and lets go of them when the component
 * unmounts or is given another conversation. Undefined until then. Passing back the id a new
 * conversation was given keeps it. What else the opening says is read when the screen is made.
 */
export function useChatScreen(opening: ChatScreenOpening): ChatScreen | undefined {
  const { agent, sessionId, deps } = opening;
  const made = useAgentConversation(agent, {
    sessionId,
    open: deps.open,
    pageSize: PAGE_SIZE,
    transport: {
      images: (attachments) => photoSources(attachments as File[]),
      reasoningEffort: (option) => (option?.id === THINK_HARDER_ID ? "high" : undefined),
      workingText: workingLabel,
    },
    adapt: fromStreamMessage<LocalMessage>,
    controller: ({ transport }, chat) =>
      new AIConversationController({
        transport,
        approver: deps.approver(chat),
        // The transport branches: a regenerate or an edit asks again beside the earlier version,
        // which the router keeps. An incognito session keeps nothing to branch from.
        ...(deps.incognito ? { actions: { edit: false, regenerate: false } } : {}),
      }),
  });
  const latest = useRef(opening);
  latest.current = opening;
  const [screen, setScreen] = useState<ChatScreen>();
  useEffect(() => {
    if (!made) return;
    const { sessionId, deps, onStarted, conversationId } = latest.current;
    const next = new ChatScreen(made, sessionId, deps, onStarted, conversationId);
    setScreen(next);
    return () => next.leave();
  }, [made]);
  return screen && screen.chat === made?.chat ? screen : undefined;
}

/**
 * One conversation on screen: its `AgentChat` (the SDK's, which reads the router's channel and
 * session) and the `AIConversationController` the AI components show, with the chat as its
 * transport, as `useChatScreen` made them. The controller keeps the question on its way, whether
 * the agent answers, errors and retrying; this keeps what is the app's own: voice mode, and
 * telling the list about a new conversation once it is used.
 *
 * A new conversation has no session until it is asked something or talked to, and the chat opens
 * it while the first question is written, since that takes seconds. One that was only looked at is
 * deleted when the screen is left.
 */
export class ChatScreen extends Store<ChatScreenSnapshot> {
  readonly chat: AgentChat<LocalMessage>;
  readonly conversation: AIConversationController;
  private readonly stops: (() => void)[] = [];
  /**
   * The tools the cards in the conversation brought to its session, by name, with what the card
   * offered that each one is for: a card shown again, such as after scrolling back to it, does
   * not bring its tool twice, and another card's offer replaces it.
   */
  private readonly brought = new Map<string, string>();
  private stopVoice: (() => void) | undefined;
  private left = false;
  /** Whether `failure` says why opening the session failed, which a session opening answers. */
  private failedToOpen = false;

  /**
   * @param made The chat and its controller, which `useChatScreen` makes and lets go of.
   * @param sessionId The conversation to carry on, or undefined for a new one.
   * @param onStarted Says which session a new conversation became, once it is first used.
   * @param conversationId The carried-on conversation's channel, as `type:id`, when the list
   * already said it, which saves looking it up before reading its messages.
   */
  constructor(
    made: AgentConversation<LocalMessage, AIConversationController>,
    private readonly sessionId: string | undefined,
    private readonly deps: ChatScreenDeps,
    onStarted: (sessionId: string) => void,
    conversationId?: string,
  ) {
    super({
      failure: undefined,
      isVoiceShown: false,
      voice: undefined,
      voiceFailure: undefined,
      voiceOpenedAt: 0,
      turnsBeforeCall: undefined,
      session: undefined,
      reservations: [],
    });
    this.chat = made.chat;
    this.conversation = made.conversation;
    let announced = sessionId !== undefined;
    this.stops.push(
      this.chat.state.subscribe(({ session, isUsed }) => {
        if (session !== this.get().session) {
          const opened = session !== undefined && this.failedToOpen;
          if (opened) this.failedToOpen = false;
          this.update(opened ? { session, failure: undefined } : { session });
        }
        // A new conversation joins the list once it is asked something or talked to.
        const id = this.chat.id;
        if (!announced && isUsed && id) {
          announced = true;
          onStarted(id);
        }
      }),
    );
    this.stops.push(
      // A question sent opens the session again, and says for itself why that failed, with a way
      // to try again: why opening failed while it was written is over.
      this.conversation.state.subscribeWithSelector(statusOf, ({ status }) => {
        if (status === "submitted" && this.failedToOpen) {
          this.failedToOpen = false;
          this.update({ failure: undefined });
        }
      }),
    );
    if (sessionId) {
      void this.preview(sessionId, conversationId);
      this.chat.prepare().catch(this.openFailed);
    }
  }

  /**
   * Says why the session would not open, until one does. Not while a question is on its way: it
   * opens the session too, and says why that failed with a way to try again.
   */
  private readonly openFailed = (cause: unknown): void => {
    if (isAIConversationAnswering(this.conversation.state.getLatestValue().status)) return;
    this.failedToOpen = true;
    this.update({ failure: messageOf(cause) });
  };

  /**
   * Gives the agent a tool a card in the conversation brings, for what the card offers (`offer`,
   * such as its tables), the first time the card shows. A card offering something else, such as
   * a second seat selector or the same one with other tables free, replaces it: the tool is for
   * the latest offer. A card is shown in a reply, so the conversation has its session by then.
   */
  async bring(name: string, offer: string, tools: Tools): Promise<void> {
    const { session } = this.get();
    const was = this.brought.get(name);
    if (!session || was === offer) return;
    this.brought.set(name, offer);
    try {
      // The session never replaces a tool in place, so that no call runs half under each: the
      // one for the earlier offer is taken back first. The session makes the changes in order.
      if (was !== undefined) await session.removeTool(name);
      await session.addTools(tools);
    } catch (cause) {
      if (this.brought.get(name) === offer) this.brought.delete(name);
      this.failedToOpen = false;
      this.update({ failure: messageOf(cause) });
    }
  }

  /** Takes back a tool a card brought, once the card has done what it was for. */
  async withdraw(name: string): Promise<void> {
    const { session } = this.get();
    if (!session || !this.brought.delete(name)) return;
    try {
      await session.removeTool(name);
    } catch (cause) {
      this.failedToOpen = false;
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

  /** Follows what the person is writing, to open a new conversation's session meanwhile. */
  draftChanged(text: string): void {
    if (this.sessionId || !text) return;
    this.chat.prepare().catch(this.openFailed);
  }

  /**
   * Switches to voice mode on this conversation, starting a session for a new one.
   *
   * Voice is started on the chat's own session, so the agent joins its call with everything said
   * so far, and what is said on the call is written into the same channel. The session's one
   * socket stays open the whole time and runs this page's tools, on the call too. The agent
   * leaving the call, or the conversation ending, ends voice mode.
   */
  async talk(): Promise<void> {
    if (this.get().isVoiceShown) return;
    this.update({ isVoiceShown: true, voiceFailure: undefined, voiceOpenedAt: Date.now() });
    try {
      // Talked to is used, as asked is: the conversation joins the list and is kept.
      const session = await this.chat.use();
      await session.voice.start();
      const voice = this.deps.voiceOf(session);
      // By id, not by time: a turn's time is when this page first saw it, so a reopened
      // conversation's earlier turns would pass for the call's. Taken once voice has started, as
      // the Swift sample does, which gives those turns time to arrive.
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
      if (over) return;
      await voice.join();
      // The agent leaving the call by itself ends voice mode too: the session goes on in writing,
      // and nothing on its socket says the call lost the agent. The agent is the participant the
      // session names as `user_id`, who the router joins the call as (not `agent_id`, the agent's
      // Chat user). Somebody else coming or going says nothing about it: only the agent having
      // been on the call and no longer being on it does.
      const call = voice.state.getLatestValue().call;
      if (call && !over && this.get().voice === voice) {
        let joined = false;
        const participants = call.state.remoteParticipants$.subscribe((others) => {
          const agent = session.state.getLatestValue().session.user_id;
          const isOn = others.some((each) => each.userId === agent);
          if (isOn) joined = true;
          else if (joined) end();
        });
        follow(() => participants.unsubscribe());
      }
    } catch (cause) {
      this.update({ voiceFailure: isDenied(cause) ? "Talking to Juno needs the microphone." : messageOf(cause) });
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

  async setMuted(muted: boolean): Promise<void> {
    await this.get().voice?.setMuted(muted).catch(() => undefined);
  }

  /** Shows Juno the camera or stops, which asks for the camera the first time. */
  async setCameraEnabled(enabled: boolean): Promise<void> {
    const voice = this.get().voice;
    if (!voice) return;
    this.update({ voiceFailure: undefined });
    try {
      await voice.setCameraEnabled(enabled);
    } catch (cause) {
      this.update({ voiceFailure: isDenied(cause) ? "Showing Juno the camera needs the camera." : messageOf(cause) });
    }
  }

  /**
   * Closes the conversation on screen. The chat deletes a new one's session if it was never used.
   * Run when another conversation is picked or the page goes. The controller is disposed of by
   * `useAgentConversation`, which closes a chat that is still open too.
   */
  leave(): void {
    if (this.left) return;
    this.hangUp();
    this.left = true;
    for (const stop of this.stops.splice(0)) stop();
    void this.chat.close();
  }

  /**
   * Reads a carried-on conversation's messages from Stream, which takes a fraction of the time its
   * session does to come back. Nothing is lost if it fails: the chat reads them once open.
   */
  private async preview(sessionId: string, conversationId: string | undefined): Promise<void> {
    const channel = await this.deps.channel(sessionId, conversationId).catch(() => undefined);
    if (!channel || this.left) return;
    await this.chat.follow(channel).catch(() => undefined);
  }
}

/**
 * Whether the browser refused a device the person did not allow: the browser's own error, or
 * Stream Video's, which says so in words.
 */
function isDenied(cause: unknown): boolean {
  if (cause instanceof DOMException && (cause.name === "NotAllowedError" || cause.name === "SecurityError")) {
    return true;
  }
  return cause instanceof Error && /permission|not allowed|denied/i.test(cause.message);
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

/** Whether the controller is answering, for a selector. */
const statusOf = ({ status }: AIConversationControllerState) => ({ status });

/** Where a session's socket is, and whether the agent is on its call, for a selector. */
const connectionOf = ({ connection, isOnCall }: SessionState) => ({ connection, isOnCall });
