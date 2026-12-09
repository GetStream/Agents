import type { PropsWithChildren } from 'react';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { AppState } from 'react-native';

import { isLive } from '@stream-io/stream-agents';
import type { AgentSessionStateValue } from '@stream-io/stream-agents/chat';
import { useStateStore } from '@stream-io/stream-agents/react';
import { authSessionSignIn, isAnswering } from '@stream-io/stream-agents-react-native';
import type { Channel, StreamChat } from 'stream-chat';
import { useStableCallback } from 'stream-chat-expo';

import { agents, agentSessions, crewBackend, streamToken } from '../agent/agents';
import { AgentConfig } from '../agent/config';
import { Conversation, type ConversationDeps, showsAgentReply } from '../agent/conversation';
import { currentConversation, phoneTimezone } from '../agent/crewTools';
import { deviceTools } from '../agent/deviceTools';

// Where a sign-in comes back to: the app's own scheme, which the web auth session hands back.
// The router takes only https or a native app's own scheme in reverse domain form (RFC 8252).
const SIGN_IN_SCHEME = 'io.getstream.expocrewassistant';
const SIGN_IN_RETURN_URL = `${SIGN_IN_SCHEME}://sign-in`;

// Carries a conversation on, or creates one, with the phone's tools declared on it. A connector's
// sign-in opens in the web auth session.
const deps: ConversationDeps = {
  open: (sessionId) =>
    sessionId
      ? // Handed back before its socket opens, so its channel shows while the router carries it on.
        agentSessions().attach(sessionId, { start: false, tools: deviceTools() })
      : agentSessions().create({ return_url: SIGN_IN_RETURN_URL, tools: deviceTools() }),
  signIn: authSessionSignIn({ callbackScheme: SIGN_IN_SCHEME }),
};

export type AppContextValue = {
  /** Whether the agent was asked to open the open conversation and hasn't written yet. */
  awaitingAgent: boolean;
  /** The open conversation: its messages, what the agent is doing, and what the person does in it. */
  conversation: Conversation | undefined;
  /** Bumped when the drawer's list of conversations may have changed. */
  conversationsVersion: number;
  /** Why the last conversation couldn't be opened. */
  failure: string | undefined;
  /** Whether the router knows who this is, so conversations can start. */
  isReady: boolean;
  /** The open conversation's session id, or `undefined` for a new one that wasn't asked anything. */
  sessionId: string | undefined;
  /** Carries on a conversation from the drawer, by its session id. */
  openConversation: (sessionId: string) => void;
  /** Starts a new conversation. The router creates it with its first question. */
  startConversation: () => void;
  /**
   * Asks with a voice memo recorded on the phone: it goes up to the conversation's channel, and the
   * router transcribes it, answers it and shows it on the person's message.
   */
  sendVoiceMemo: (uri: string) => Promise<void>;
  /**
   * What happened that the open conversation was opened about, which the backend can be told of
   * again when the agent couldn't answer it (`retellEvent`).
   */
  event: CrewEvent | undefined;
  /** Tells the backend again of the event the agent couldn't answer. */
  retellEvent: () => void;
  /** Starts a new conversation and asks it `text`, as a flow or a scanned code does. */
  startConversationWith: (text: string) => void;
  /**
   * Starts a new conversation that the agent opens, about something that happened, such as a
   * clock-in: the restaurant's systems would tell the backend, here the app does.
   */
  startConversationAbout: (event: CrewEvent) => void;
};

export const AppContext = React.createContext<AppContextValue>({
  awaitingAgent: false,
  conversation: undefined,
  conversationsVersion: 0,
  event: undefined,
  failure: undefined,
  isReady: false,
  openConversation: () => {},
  retellEvent: () => {},
  sendVoiceMemo: () => Promise.resolve(),
  sessionId: undefined,
  startConversation: () => {},
  startConversationAbout: () => {},
  startConversationWith: () => {},
});

/** What the restaurant's systems tell the agent about, so it speaks first. */
export type CrewEvent = 'clock_in' | 'clock_out' | 'back_from_time_off' | 'onboarding';

// Tells the backend what happened, which has the agent open the conversation about it.
const tellBackend = (kind: CrewEvent, sessionId: string) =>
  crewBackend('events', {
    body: {
      kind,
      session_id: sessionId,
      timezone: phoneTimezone(),
    },
  });

// Tells the backend of an event in `conversation`, and only then counts the conversation as used,
// as a question does: one where it never got through isn't listed, and is deleted when the person
// leaves it.
const tellAbout = async (conversation: Conversation, kind: CrewEvent) => {
  const session = await conversation.open();
  await tellBackend(kind, session.id);
  conversation.use(session.id);
};

// What the recorder wrote, by its file's extension.
const audioTypeOf = (uri: string) => (/\.(m4a|mp4)$/i.test(uri) ? 'audio/mp4' : 'audio/aac');

const messageOf = (error: unknown) => (error instanceof Error ? error.message : String(error));

/**
 * The conversation the provider shows: the one to carry on, or none for a new one. `then` is done
 * in it once it shows, such as asking it a flow's text. Each one shown has a `key` of its own, so
 * a new conversation started from a new one is another conversation.
 */
type Target = { key: number; sessionId?: string; then?: (conversation: Conversation) => void };

/** The conversation made for the target with `key`. */
type MadeFor = { key: number; conversation: Conversation };

/**
 * What the provider follows of the shown conversation: its session, whether the agent has written,
 * and what it is doing.
 */
const shownOf = ({ messages, session, status }: AgentSessionStateValue) => ({
  hasShownReply: messages.some(showsAgentReply),
  session,
  status,
});

/** Whether a question is on its way, for a selector. */
const askingOf = ({ messages }: AgentSessionStateValue) => ({
  asking: messages.some((message) => message.isPending),
});

// The event each conversation was opened about, so the backend can be told again when the agent
// couldn't answer it.
const events = new WeakMap<Conversation, CrewEvent>();

export const AppProvider = ({ client, children }: PropsWithChildren<{ client: StreamChat }>) => {
  const [target, setTarget] = useState<Target>({ key: 0 });
  const [madeFor, setMadeFor] = useState<MadeFor>();
  const [failure, setFailure] = useState<string>();
  const [isReady, setIsReady] = useState(false);
  const [conversationsVersion, setConversationsVersion] = useState(0);
  const listChanged = useStableCallback(() => setConversationsVersion((version) => version + 1));
  // The conversation the agent was asked to open, about an event.
  const [awaited, setAwaited] = useState<Conversation>();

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
  const current = useRef(conversation);
  current.current = conversation;

  const followed = useStateStore(conversation?.state.state, shownOf);
  const session = followed?.session;
  const awaitingAgent =
    conversation !== undefined && conversation === awaited && !followed?.hasShownReply;
  const event = conversation && events.get(conversation);

  useEffect(() => {
    currentConversation.sessionId = session?.id;
  }, [session]);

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

  // A question on its way clears why something before it failed.
  useEffect(() => {
    if (!conversation) return;
    return conversation.state.state.subscribeWithSelector(askingOf, ({ asking }) => {
      if (asking) setFailure(undefined);
    });
  }, [conversation]);

  // Does what the target asked for in its conversation once it shows, once.
  const done = useRef<Target | undefined>(undefined);
  useEffect(() => {
    if (!conversation || !target.then || done.current === target) return;
    done.current = target;
    target.then(conversation);
  }, [conversation, target]);

  // A new conversation is only shown: the router creates it with its first question, so one
  // that is never asked anything isn't left in the drawer.
  const startConversation = useStableCallback(() => {
    setFailure(undefined);
    setTarget(({ key }) => ({ key: key + 1 }));
  });

  const startConversationWith = useStableCallback((text: string) => {
    setFailure(undefined);
    setTarget(({ key }) => ({
      key: key + 1,
      then: (next) => next.state.createResponse(text),
    }));
  });

  const startConversationAbout = useStableCallback((kind: CrewEvent) => {
    setFailure(undefined);
    setTarget(({ key }) => ({
      key: key + 1,
      then: (next) => {
        events.set(next, kind);
        setAwaited(next);
        // Nothing is asked here, but once the backend has the event the conversation is used:
        // the agent writes first, and it is kept and listed.
        tellAbout(next, kind).catch((error: unknown) => {
          setAwaited((was) => (was === next ? undefined : was));
          if (current.current === next) setFailure(messageOf(error));
        });
      },
    }));
  });

  const sendVoiceMemo = useStableCallback(async (uri: string) => {
    const shown = current.current;
    if (!shown) return;
    setFailure(undefined);
    try {
      const { channel } = await (await shown.open()).chat();
      const name = uri.split('/').pop() ?? 'voice-memo.aac';
      const { file } = await (channel as Channel).uploadChannelFile({
        file: { name, type: audioTypeOf(uri), uri },
      });
      if (!file) throw new Error('The voice memo did not upload');
      // The router transcribes it and answers it, as it would a question in words.
      shown.state.createResponse('', { audio: { url: file } });
    } catch (error) {
      setFailure(messageOf(error));
    }
  });

  const retellEvent = useStableCallback(() => {
    const shown = current.current;
    const event = shown && events.get(shown);
    if (!shown || !event) return;
    setFailure(undefined);
    shown.state.clearError();
    tellAbout(shown, event).catch((error: unknown) => setFailure(messageOf(error)));
  });

  const sessionId = session?.id ?? target.sessionId;
  const openConversation = useStableCallback((next: string) => {
    if (next === sessionId) {
      return;
    }
    setFailure(undefined);
    setTarget(({ key }) => ({ key: key + 1, sessionId: next }));
  });

  // The session's socket drops once the app has been in the background a while. Coming back, the
  // open conversation is carried on in a new one, so what the agent does shows again.
  useEffect(() => {
    const subscription = AppState.addEventListener('change', (state) => {
      const shown = current.current;
      if (state !== 'active' || !shown) return;
      const { session: held } = shown.state.state.getLatestValue();
      if (held && !isLive(held.state.getLatestValue())) shown.state.open();
    });
    return () => subscription.remove();
  }, []);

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
      awaitingAgent,
      conversation,
      conversationsVersion,
      event,
      failure,
      isReady,
      openConversation,
      retellEvent,
      sendVoiceMemo,
      sessionId,
      startConversation,
      startConversationAbout,
      startConversationWith,
    }),
    [
      awaitingAgent,
      conversation,
      conversationsVersion,
      event,
      failure,
      isReady,
      openConversation,
      retellEvent,
      sendVoiceMemo,
      sessionId,
      startConversation,
      startConversationAbout,
      startConversationWith,
    ],
  );

  return <AppContext.Provider value={contextValue}>{children}</AppContext.Provider>;
};

export const useAppContext = () => React.useContext(AppContext);
