import type { Session } from '@stream-io/stream-agents';
import { AgentSessionState, type AgentSessionStateValue } from '@stream-io/stream-agents/chat';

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
 * with. One whose session was opened but never asked anything is deleted when it is left, so it
 * isn't left in the drawer. A carried-on conversation shows its channel while the router carries
 * it on.
 */
export class Conversation {
  /** The conversation: its messages, what the agent is doing, and its session once it has one. */
  readonly state: AgentSessionState;
  /** Tells it apart from the one shown before it, for a React key. */
  readonly key = `conversation-${++keys}`;
  /** Whether it carries on a conversation from the drawer, rather than starting a new one. */
  readonly carriesOn: boolean;
  /** The session once something was asked in it. A new conversation joins the drawer then. */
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
        if (session && messages.some((message) => message.role === 'user')) this.used(session.id);
      }),
    );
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

  /** Counts the conversation as used, which names a new one to the drawer. */
  private used(sessionId: string): void {
    if (this.usedSessionId !== undefined) return;
    this.usedSessionId = sessionId;
    if (!this.carriesOn) this.onStarted(sessionId);
  }
}

/** The session and what was asked in it, for a selector. */
const asked = ({ session, messages }: AgentSessionStateValue) => ({ session, messages });

/** Where the conversation is with its session, for a selector. */
const connectionOf = ({ connection }: AgentSessionStateValue) => ({ connection });
