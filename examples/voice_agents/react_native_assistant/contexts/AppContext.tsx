import type { PropsWithChildren } from 'react';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { type SessionActivity, type SessionState } from '@stream-io/stream-agents';
import { type OpenAgentSession } from '@stream-io/stream-agents/chat';
import { type AgentConversation, useAgentConversation } from '@stream-io/stream-agents/react';
import type { LocalMessage, StreamChat } from 'stream-chat';
import { useStableCallback, useStateStore } from 'stream-chat-expo';
import {
  AIClientIdentity,
  AIConversationController,
  createAuthSessionAuthorizer,
  fromStreamMessage,
  parseMessageParts,
} from 'stream-chat-expo/ai-components';

import { agents, agentSessions, streamToken } from '../agent/agents';
import { AgentConfig } from '../agent/config';
import {
  type Chat,
  type ChatState,
  isAgentReply,
  whenUsed,
} from '../agent/conversation';
import { createDeviceTools } from '../agent/deviceTools';
import { imagesOf } from '../agent/photos';
import { formatSaved } from '../agent/replyFormat';
import { THINK_HARDER } from '../chatOptions';

const IDLE: SessionActivity = { kind: 'idle', skills: [] };

// This install, for the tool calls addressed to it.
const clientId = AIClientIdentity.installId();

// The tools this phone runs for the agent, such as telling it the local time.
const deviceTools = createDeviceTools({ clientId, userId: AgentConfig.user.id });

// Where a sign-in comes back to: the app's own scheme, which the web auth session hands back.
// The router takes only https or a native app's own scheme in reverse domain form (RFC 8252).
const SIGN_IN_SCHEME = 'io.getstream.expochatgptsample';
const SIGN_IN_RETURN_URL = `${SIGN_IN_SCHEME}://sign-in`;

// A connector's sign-in opens in the web auth session, and declining one goes over the session's
// socket, which opens for it in a conversation that was only read so far. It throws when it
// can't send, so the card lets the person answer again.
const authorizerFor = (chat: Chat) =>
  createAuthSessionAuthorizer({
    callbackScheme: SIGN_IN_SCHEME,
    decline: async (call) => (await chat.session()).declineLogin(call.id),
  });

export type AppContextValue = {
  /** What the agent is doing in the open conversation, from the session's socket. */
  agentState: SessionActivity;
  /** The open conversation's messages and live reasoning. */
  chat: Chat | undefined;
  /** The open conversation's state, and what the person does in it. */
  conversation: AIConversationController | undefined;
  /** Bumped when the drawer's list of conversations may have changed. */
  conversationsVersion: number;
  /** Why the last conversation couldn't be opened. */
  failure: string | undefined;
  /**
   * Whether the router knows who this is. Until then a request has no user, and in noauth mode the
   * router takes it for the backend's, which sees everybody's conversations.
   */
  isReady: boolean;
  /** The open conversation's session id, or `undefined` for a new one that wasn't asked anything. */
  sessionId: string | undefined;
  /**
   * Carries on a conversation from the drawer, by its session id. Its messages show as soon as its
   * channel, `type:id` as the router lists it, is read.
   */
  openConversation: (sessionId: string, conversationId?: string) => void;
  /** Starts a new conversation. The router creates it with its first question. */
  startConversation: () => void;
};

export const AppContext = React.createContext<AppContextValue>({
  agentState: IDLE,
  chat: undefined,
  conversation: undefined,
  conversationsVersion: 0,
  failure: undefined,
  isReady: false,
  openConversation: () => {},
  sessionId: undefined,
  startConversation: () => {},
});

const messageOf = (error: unknown) => (error instanceof Error ? error.message : String(error));

// What the provider follows of the messages: the latest reply, whose calls this phone runs, and
// the session, once one is open.
const selector = ({ messages, session }: ChatState) => ({
  lastReply: [...messages].reverse().find(isAgentReply),
  session,
});

// Carries a conversation on, or creates one, with the phone's tools declared on it.
const openSession: OpenAgentSession = (sessionId) =>
  sessionId
    ? agentSessions().attach(sessionId, { tools: deviceTools.sessionTools() })
    : // A conversation keeps the format it starts with: one changing in Settings goes first.
      formatSaved().then(() =>
        agentSessions().create({
          return_url: SIGN_IN_RETURN_URL,
          tools: deviceTools.sessionTools(),
        }),
      );

/**
 * The conversation the provider shows: the one to carry on, or none for a new one. One opened from
 * the drawer is `opened`, with its channel when the drawer named it. Each one shown has a `key` of
 * its own, so a new conversation started from a new one is another conversation.
 */
type Target = { key: number; sessionId?: string; conversationId?: string; opened?: boolean };

/** A conversation the provider shows, and its state for the AI components. */
type Made = AgentConversation<LocalMessage, AIConversationController>;

/** The conversation made for the target with `key`, or undefined until it is made. */
type MadeFor = { key: number; made: Made | undefined };

/**
 * Makes the conversation the provider shows, and hands it up with the target's key. Unmounting
 * it, as another `key` does, lets the conversation go.
 *
 * Asking goes through the session, which records the question in the channel and answers it
 * there; the router takes photos as data URIs, and thinking harder as a high reasoning effort. A
 * reply written again, or a question edited, keeps its earlier versions, which the transport
 * switches between with ‹ i/n ›.
 */
const ConversationMaker = ({
  targetKey,
  sessionId,
  onMade,
}: {
  targetKey: number;
  sessionId: string | undefined;
  onMade: (made: MadeFor) => void;
}) => {
  const made = useAgentConversation(agents.agent(AgentConfig.agentName), {
    sessionId,
    open: openSession,
    transport: {
      images: imagesOf,
      reasoningEffort: (option) => (option?.id === THINK_HARDER.id ? 'high' : undefined),
    },
    adapt: fromStreamMessage<LocalMessage>,
    controller: ({ transport, approver }, chat) =>
      new AIConversationController({
        approver: approver && { ...approver, authorizer: authorizerFor(chat) },
        transport,
      }),
    approver: { clientId, userId: AgentConfig.user.id },
  });
  useEffect(() => onMade({ key: targetKey, made }), [targetKey, made, onMade]);
  return null;
};

/** What the agent is doing in a session, for a selector. */
const activityOf = ({ activity }: SessionState) => ({ activity });

export const AppProvider = ({ client, children }: PropsWithChildren<{ client: StreamChat }>) => {
  const [target, setTarget] = useState<Target>({ key: 0 });
  const [madeFor, setMadeFor] = useState<MadeFor>();
  const [failure, setFailure] = useState<string>();
  const [agentState, setAgentState] = useState<SessionActivity>(IDLE);
  const [conversationsVersion, setConversationsVersion] = useState(0);
  const [isReady, setIsReady] = useState(false);

  // The one made for the target shown, not the one before it while that is let go of. Nothing is
  // shown until the router knows who this is.
  const made = madeFor?.key === target.key ? madeFor.made : undefined;
  const chat = isReady ? made?.chat : undefined;
  const conversation = isReady ? made?.conversation : undefined;
  const shown = useRef(chat);
  shown.current = chat;

  const followed = useStateStore(chat?.state, selector);
  const session = followed?.session;

  // Runs the calls of the latest reply that wait for this phone, each once.
  const lastReply = followed?.lastReply;
  useEffect(() => {
    if (!lastReply) return;
    deviceTools.runner.run(parseMessageParts(lastReply.attachments), (call, result) =>
      deviceTools.send(call.id, result),
    );
  }, [lastReply]);

  // The router lists a new conversation once its first question created it.
  useEffect(() => {
    if (!chat) return;
    return whenUsed(chat, () => setConversationsVersion((version) => version + 1));
  }, [chat]);

  // A conversation from the drawer: the channel, when the drawer named it, since reading it is
  // quick, and carrying the session on, which waits for something to need it, would also mark the
  // conversation active.
  const opened = useRef<Chat | undefined>(undefined);
  useEffect(() => {
    if (!chat || !target.opened || opened.current === chat) return;
    opened.current = chat;
    const [type, ...id] = (target.conversationId ?? '').split(':');
    const following = target.conversationId
      ? chat.follow(client.channel(type || 'agent', id.join(':')))
      : chat.session();
    void following.catch((error: unknown) => {
      if (shown.current === chat) setFailure(messageOf(error));
    });
  }, [chat, client, target]);

  // A new conversation is only shown: the router creates it with its first question, so one
  // that is never asked anything isn't left in the drawer.
  const startConversation = useStableCallback(() => {
    setFailure(undefined);
    setTarget(({ key }) => ({ key: key + 1 }));
  });

  const openConversation = useStableCallback((sessionId: string, conversationId?: string) => {
    if (sessionId === chat?.id) {
      return;
    }
    setFailure(undefined);
    setTarget(({ key }) => ({ conversationId, key: key + 1, opened: true, sessionId }));
  });

  // The open conversation: what the agent is doing, from the session's socket, once one is open.
  useEffect(() => {
    if (!session) {
      setAgentState(IDLE);
      return;
    }
    return session.state.subscribeWithSelector(activityOf, ({ activity }, before) => {
      setAgentState(activity);
      // The router titles a conversation as it answers: once a reply is over, not each time the
      // person has been heard, which is idle too.
      const answered = before?.activity.kind === 'responding' || before?.activity.kind === 'working';
      if (answered && activity.kind === 'idle') setConversationsVersion((version) => version + 1);
    });
  }, [session]);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        // The router and Stream Chat as the same user, on the app's own chat client.
        await agents.setUser(AgentConfig.user, streamToken);
        agents.use({ chat: client });
        if (!cancelled) {
          setIsReady(true);
        }
      } catch (error) {
        setFailure(messageOf(error));
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [client]);

  const sessionId = session?.id ?? chat?.id;
  const contextValue = useMemo(
    () => ({
      agentState,
      chat,
      conversation,
      conversationsVersion,
      failure,
      isReady,
      openConversation,
      sessionId,
      startConversation,
    }),
    [
      agentState,
      chat,
      conversation,
      conversationsVersion,
      failure,
      isReady,
      openConversation,
      sessionId,
      startConversation,
    ],
  );

  return (
    <AppContext.Provider value={contextValue}>
      <ConversationMaker
        key={target.key}
        onMade={setMadeFor}
        sessionId={target.sessionId}
        targetKey={target.key}
      />
      {children}
    </AppContext.Provider>
  );
};

export const useAppContext = () => React.useContext(AppContext);
