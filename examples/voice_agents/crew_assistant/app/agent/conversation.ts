import type { Session } from '@stream-io/stream-agents';
import {
  type AIMessage,
  AgentSessionState,
  type AgentSessionStateValue,
  type MessagePart,
} from '@stream-io/stream-agents/chat';

import { DISPLAY_TITLES } from './crewTools';

/** What a conversation does with the router, handed in so the conversation itself holds no client. */
export type ConversationDeps = {
  /**
   * Carries on the conversation `sessionId` names, or starts one for undefined. One carried on is
   * handed back unstarted (`attach` with `start: false`), so its channel shows while the router
   * carries it on.
   */
  open: (sessionId: string | undefined) => Promise<Session>;
  /** Opens a connector's sign-in, and says whether the person signed in. */
  signIn: (url: string) => Promise<boolean>;
};

let keys = 0;

/**
 * One conversation on screen: the SDK's `AgentSessionState`, which opens the session, shows its
 * channel and answers its tools' questions and sign-ins, and what is the app's own beside it:
 * telling the drawer about a new conversation once it is used. The counterpart of
 * react_assistant's `ChatScreen`.
 *
 * A new conversation has no session until it is asked something, which the router creates it
 * with, or until the app needs one to tell the backend of an event. One whose session was opened
 * but never used is deleted when it is left, so it isn't left in the drawer. A carried-on
 * conversation shows its channel while the router carries it on.
 */
export class Conversation {
  /** The conversation: its messages, what the agent is doing, and its session once it has one. */
  readonly state: AgentSessionState;
  /** Tells it apart from the one shown before it, for a React key. */
  readonly key = `conversation-${++keys}`;
  /** Whether it carries on a conversation from the drawer, rather than starting a new one. */
  readonly carriesOn: boolean;
  /** The session once something used it. A new conversation joins the drawer then. */
  private usedSessionId: string | undefined;
  private left = false;
  private readonly stops: (() => void)[] = [];

  /**
   * @param sessionId The conversation to carry on, or undefined for a new one.
   * @param onStarted Says which session a new conversation became, once it is first used.
   */
  constructor(
    sessionId: string | undefined,
    deps: ConversationDeps,
    private readonly onStarted: (sessionId: string) => void,
  ) {
    this.carriesOn = sessionId !== undefined;
    this.state = AgentSessionState.create(
      // Opened again with the session it has once that one dropped, such as a new conversation's,
      // rather than as a conversation of its own.
      (id) => deps.open(id ?? sessionId),
      {
        // A new conversation opens nothing until it is asked something.
        startsImmediately: this.carriesOn,
        // It goes on for the person's other devices.
        closeOnDispose: false,
        signIn: deps.signIn,
      },
    );
    this.stops.push(
      this.state.state.subscribeWithSelector(asked, ({ session, messages }) => {
        // Used once the person asked something in it, as soon as the question is on its way.
        if (session && messages.some((message) => message.role === 'user')) this.use(session.id);
      }),
    );
  }

  /**
   * The conversation's session, opened if it isn't yet, once its socket is open: for what the app
   * tells the crew backend about it, or uploads to its channel. Rejects with why it couldn't be
   * opened, or when the conversation was left first. react_assistant's `ChatScreen.open`.
   */
  open(): Promise<Session> {
    this.state.open();
    return new Promise((resolve, reject) => {
      const stop = this.state.state.subscribeWithSelector(opened, ({ connection, session }) => {
        if (this.left) {
          reject(new Error('The conversation was left.'));
        } else if (connection.kind === 'failed') {
          reject(connection.cause ?? new Error(connection.message));
        } else if (connection.kind === 'ready' && session) {
          resolve(session);
        } else {
          return;
        }
        // Told at once, while subscribing: let go of once that is over.
        queueMicrotask(() => stop());
      });
    });
  }

  /**
   * Counts the conversation as used, which names a new one to the drawer and keeps it when it is
   * left. A question does it by itself; an event the backend has does it once the backend has it.
   */
  use(sessionId: string): void {
    if (this.usedSessionId !== undefined) return;
    this.usedSessionId = sessionId;
    if (!this.carriesOn) this.onStarted(sessionId);
  }

  /**
   * Closes the conversation on screen: run when another conversation is picked. It is let go of,
   * so it goes on for the person's other devices. A new conversation's session that was opened and
   * never used is deleted, so it is not left in the drawer.
   */
  leave(): void {
    if (this.left) return;
    this.left = true;
    for (const stop of this.stops.splice(0)) stop();
    void this.closeState();
  }

  private async closeState(): Promise<void> {
    const unused = !this.carriesOn && this.usedSessionId === undefined;
    // A session being opened is waited for, so a new conversation's is deleted too. Anything
    // else is closed at once, so nothing more is asked of the router.
    if (unused && this.state.state.getLatestValue().connection.kind === 'connecting') {
      await new Promise<void>((resolve) => {
        const stop = this.state.state.subscribeWithSelector(connectionOf, ({ connection }) => {
          if (connection.kind === 'connecting') return;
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
}

/** The session and what was asked in it, for a selector. */
const asked = ({ session, messages }: AgentSessionStateValue) => ({ session, messages });

/** Where the conversation is with its session, for a selector. */
const connectionOf = ({ connection }: AgentSessionStateValue) => ({ connection });

/** Whether the session is open, for a selector. */
const opened = ({ connection, session }: AgentSessionStateValue) => ({ connection, session });

/**
 * A reply of the agent's that has something to show: the router writes it empty first and fills
 * it in, and the conversation hides it until then.
 */
export const showsAgentReply = (message: AIMessage) =>
  message.role === 'assistant' &&
  (!message.isGenerating ||
    !!message.text ||
    message.parts.length > 0 ||
    message.attachments.length > 0);

// A step the router titled from its tool's name, as it does one whose tool declared no title:
// `search_handbook` is "Search handbook".
const titledFromName = (title: string, name: string) =>
  title.toLowerCase() === name.replace(/[_-]+/g, ' ').trim().toLowerCase();

/**
 * Titles the steps of the backend's tools, which the router shows by their names, from
 * `DISPLAY_TITLES`.
 */
export const withTitles = (parts: readonly MessagePart[]): readonly MessagePart[] => {
  const untitled = (part: MessagePart) =>
    part.type === 'tool' &&
    !!DISPLAY_TITLES[part.call.name] &&
    titledFromName(part.call.title, part.call.name);
  return parts.some(untitled)
    ? parts.map((part) =>
        part.type === 'tool' && untitled(part)
          ? { ...part, call: { ...part.call, title: DISPLAY_TITLES[part.call.name] } }
          : part,
      )
    : parts;
};
