import type { PropsWithChildren } from 'react';
import React, { useEffect, useMemo, useState } from 'react';

import type { AgentSessionStateValue } from '@stream-io/stream-agents/chat';
import { useStateStore } from '@stream-io/stream-agents/react';
import { authSessionSignIn, isAnswering } from '@stream-io/stream-agents-react-native';
import type { StreamChat } from 'stream-chat';
import { useStableCallback } from 'stream-chat-expo';

import { agents, agentSessions, streamToken } from '../agent/agents';
import { AgentConfig } from '../agent/config';
import { Conversation, type ConversationDeps } from '../agent/conversation';
import { deviceTools } from '../agent/deviceTools';
import { formatSaved } from '../agent/replyFormat';

// Where a sign-in comes back to: the app's own scheme, which the web auth session hands back.
// The router takes only https or a native app's own scheme in reverse domain form (RFC 8252).
const SIGN_IN_SCHEME = 'io.getstream.expochatgptsample';
const SIGN_IN_RETURN_URL = `${SIGN_IN_SCHEME}://sign-in`;

// Carries a conversation on, or creates one, with the phone's tools declared on it. A connector's
// sign-in opens in the web auth session.
const deps: ConversationDeps = {
  open: (sessionId) =>
    sessionId
      ? // Handed back before its socket opens, so its channel shows while the router carries it on.
        agentSessions().attach(sessionId, { start: false, tools: deviceTools() })
      : // A conversation keeps the format it starts with: one changing in Settings goes first.
        formatSaved().then(() =>
          agentSessions().create({
            return_url: SIGN_IN_RETURN_URL,
            tools: deviceTools(),
          }),
        ),
  signIn: authSessionSignIn({ callbackScheme: SIGN_IN_SCHEME }),
};

export type AppContextValue = {
  /** The open conversation: its messages, what the agent is doing, and what the person does in it. */
  conversation: Conversation | undefined;
  /** Bumped when the drawer's list of conversations may have changed. */
  conversationsVersion: number;
  /** Why the router couldn't be signed in to. */
  failure: string | undefined;
  /**
   * Whether the router knows who this is. Until then a request has no user, and in proxy mode the
   * router takes it for the backend's, which sees everybody's conversations.
   */
  isReady: boolean;
  /** The open conversation's session id, or `undefined` for a new one that wasn't asked anything. */
  sessionId: string | undefined;
  /** Carries on a conversation from the drawer, by its session id. */
  openConversation: (sessionId: string) => void;
  /** Starts a new conversation. The router creates it with its first question. */
  startConversation: () => void;
};

export const AppContext = React.createContext<AppContextValue>({
  conversation: undefined,
  conversationsVersion: 0,
  failure: undefined,
  isReady: false,
  openConversation: () => {},
  sessionId: undefined,
  startConversation: () => {},
});

const messageOf = (error: unknown) => (error instanceof Error ? error.message : String(error));

/**
 * The conversation the provider shows: the one to carry on, or none for a new one. Each one shown
 * has a `key` of its own, so a new conversation started from a new one is another conversation.
 */
type Target = { key: number; sessionId?: string };

/** The conversation made for the target with `key`. */
type MadeFor = { key: number; conversation: Conversation };

/** The session and what the agent is doing, for a selector. */
const shownOf = ({ session, status }: AgentSessionStateValue) => ({ session, status });

export const AppProvider = ({ client, children }: PropsWithChildren<{ client: StreamChat }>) => {
  const [target, setTarget] = useState<Target>({ key: 0 });
  const [madeFor, setMadeFor] = useState<MadeFor>();
  const [failure, setFailure] = useState<string>();
  const [conversationsVersion, setConversationsVersion] = useState(0);
  const [isReady, setIsReady] = useState(false);
  const listChanged = useStableCallback(() => setConversationsVersion((version) => version + 1));

  // The conversation shown, made once the router knows who this is, and left when another is
  // picked. Made in an effect and left in its cleanup, so StrictMode's second mount makes a fresh
  // one. A new conversation joins the drawer once it is used.
  useEffect(() => {
    if (!isReady) return;
    const conversation = new Conversation(target.sessionId, deps, listChanged);
    setMadeFor({ conversation, key: target.key });
    return () => conversation.leave();
  }, [isReady, listChanged, target]);

  // The one made for the target shown, not the one before it while that is let go of.
  const conversation = madeFor?.key === target.key ? madeFor.conversation : undefined;
  const session = useStateStore(conversation?.state.state, shownOf)?.session;

  // The router titles a conversation as it answers: once a reply is over, not each time the
  // person has been heard.
  useEffect(() => {
    if (!conversation) return;
    let wasAnswering = false;
    return conversation.state.state.subscribeWithSelector(shownOf, ({ status }) => {
      const answering = isAnswering(status);
      if (wasAnswering && !answering) listChanged();
      wasAnswering = answering;
    });
  }, [conversation, listChanged]);

  // A new conversation is only shown: the router creates it with its first question, so one
  // that is never asked anything isn't left in the drawer.
  const startConversation = useStableCallback(() => {
    setTarget(({ key }) => ({ key: key + 1 }));
  });

  const sessionId = session?.id ?? target.sessionId;
  const openConversation = useStableCallback((next: string) => {
    if (next === sessionId) {
      return;
    }
    setTarget(({ key }) => ({ key: key + 1, sessionId: next }));
  });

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

  const contextValue = useMemo(
    () => ({
      conversation,
      conversationsVersion,
      failure,
      isReady,
      openConversation,
      sessionId,
      startConversation,
    }),
    [
      conversation,
      conversationsVersion,
      failure,
      isReady,
      openConversation,
      sessionId,
      startConversation,
    ],
  );

  return <AppContext.Provider value={contextValue}>{children}</AppContext.Provider>;
};

export const useAppContext = () => React.useContext(AppContext);
