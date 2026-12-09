import type { AgentSessionStateValue, ToolPart } from "@stream-io/stream-agents/chat";
import { useStateStore } from "@stream-io/stream-agents/react";
import {
  AIReplyActionsView,
  AIUIHost,
  aiUIActionJSON,
  AssistantMessageItem,
  isAnswering,
  MessageComposer,
  MessageComposerState,
  MessageList,
  SuggestionsView,
  type AgentSessionComponentFactory,
  type AssistantMessageParams,
  type ChatOption,
  type MessageComposerFactory,
  type MessageListActions,
} from "@stream-io/stream-agents-react";
import { createA2UIRenderer } from "@stream-io/stream-agents-react/a2ui";
import { createOpenUIRenderer } from "@stream-io/stream-agents-react/openui";
import { useContext, useEffect, useMemo, useRef, useState } from "react";

import { Assistant } from "./assistant";
import type { ChatScreen } from "./chatScreen";
import { messageOf } from "./errors";
import { useStore } from "./store";
import { ChatScreenContext, tripComponents } from "./tripComponents";

const STARTERS = [
  "What's on my calendar today?",
  "Remind me to call mum at 6pm",
  "Plan a weekend in Lisbon",
  "What should I cook tonight?",
];

/** The composer's way to ask with more time to reason. */
export const THINK_HARDER: ChatOption = {
  id: "think_harder",
  title: "Think harder",
  description: "More time to reason before answering",
  shortTitle: "Think",
  reasoningEffort: "high",
};

const CHAT_OPTIONS: readonly ChatOption[] = [THINK_HARDER];

/** Regenerating and editing, which the state offers only where there are versions to keep. */
const ACTIONS: MessageListActions = ["regenerate", "rate", "edit"];

const shown = ({ connection, hasMessages, status }: AgentSessionStateValue) => ({ connection, hasMessages, status });

/**
 * One conversation: the messages, the composer floating over the bottom of them, and the way into
 * voice mode.
 *
 * Everything about the conversation is the SDK's `AgentSessionState` (`screen.state`): the
 * question on its way, whether the agent thinks or writes, an error with a way to try again, the
 * reply actions and the Send button turning into Stop. Stream's views show it.
 */
export function ChatView({ screen }: { screen: ChatScreen }) {
  const { state } = screen;
  const { failure: screenFailure } = useStore(screen);
  const { connection, hasMessages, status } = useStateStore(state.state, shown);
  const [barHeight, setBarHeight] = useState(0);
  const bar = useRef<HTMLDivElement>(null);
  const { ui, unsent } = useGeneratedUI(screen);
  const [composer] = useState(() => new MessageComposerState());

  useEffect(() => {
    const element = bar.current;
    if (!element) return;
    const observer = new ResizeObserver(() => setBarHeight(element.offsetHeight));
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  // A new conversation opens its session while its first question is written.
  useEffect(() => composer.subscribe(() => screen.draftChanged(composer.getSnapshot().text)), [composer, screen]);

  const isWelcoming = !hasMessages && (!screen.carriesOn || connection.kind === "ready");
  // A question that failed says why itself, with Try again, under the conversation.
  const openFailure = connection.kind === "failed" && status.kind !== "error" ? connection.message : undefined;

  return (
    <div className="chat str-agents">
      <MessageList actions={ACTIONS} bottomInset={barHeight} componentFactory={COMPONENTS} state={state} ui={ui} />
      {/* The conversation fades away under the composer, rather than stopping at a hairline. */}
      <div className="composer-bar" ref={bar}>
        {isWelcoming && <SuggestionsView onSuggestionTap={(text) => state.createResponse(text)} suggestions={STARTERS} />}
        {(screenFailure ?? unsent) && <p className="failure-pill">{screenFailure ?? unsent}</p>}
        {!screenFailure && !unsent && openFailure && (
          <p className="failure-pill">
            {openFailure}{" "}
            <button className="link-button" onClick={() => state.retry()} type="button">
              Try again
            </button>
          </p>
        )}
        <MessageComposer
          chatOptions={CHAT_OPTIONS}
          composerFactory={COMPOSER}
          composerState={composer}
          state={state}
        />
      </div>
    </div>
  );
}

/**
 * The UI the agent writes for a reply, in place of its text: A2UI or OpenUI, with the app's own
 * trip components beside each format's own. What the person does in it is their next question,
 * in their words, carrying the action, so it shows at once like anything they ask. One the screen
 * can't send yet, while the agent still answers, fails, and says why where a failed question
 * does, rather than doing nothing.
 */
function useGeneratedUI(screen: ChatScreen): { ui: AIUIHost; unsent: string | undefined } {
  const [unsent, setUnsent] = useState<string>();
  const ui = useMemo(
    () =>
      new AIUIHost({
        components: tripComponents,
        renderers: [createA2UIRenderer(), createOpenUIRenderer()],
        onError: (error) => setUnsent(messageOf(error)),
        send: async (action) => {
          setUnsent(undefined);
          const { state } = screen;
          if (isAnswering(state.state.getLatestValue().status)) {
            throw new Error(`"${action.label}" wasn't sent: Juno is still answering. Try again once it's done.`);
          }
          state.createResponse(action.label, { uiAction: aiUIActionJSON(action) });
        },
      }),
    [screen],
  );
  // It no longer applies once the agent has answered.
  const answering = useStateStore(screen.state.state, answeringOf).answering;
  useEffect(() => {
    if (!answering) setUnsent(undefined);
  }, [answering]);
  return { ui, unsent };
}

const answeringOf = ({ status }: AgentSessionStateValue) => ({ answering: isAnswering(status) });

/**
 * A reply, whose tools that ask first are answered as the person signed in here. The router
 * addresses a question to the person whose message the call answers, and the state shows it only
 * to them; the answer goes back over the session's socket, which is also what runs the tool once
 * it is allowed. A connector's sign-in opens in a popup, which the router sends back to this
 * page's origin once the account is connected (`popupSignIn`).
 */
function JunoReply(props: AssistantMessageParams) {
  const { parts, state } = props;
  return (
    <AssistantMessageItem
      {...props}
      onDecideTool={(toolCallId, allowed) => {
        const call = parts.find((part): part is ToolPart => part.type === "tool" && part.call.id === toolCallId)?.call;
        // A reminder alerts with a notification, which a browser lets a page ask for only in a
        // click: this is that click.
        if (allowed && call?.name === "add_reminder" && "Notification" in window && Notification.permission === "default") {
          void Notification.requestPermission();
        }
        state?.decideTool(toolCallId, allowed);
      }}
    />
  );
}

/** What a conversation shows before anything is said, or while a listed one opens. */
function Empty() {
  const screen = useContext(ChatScreenContext);
  const { connection } = useStateStore(screen!.state.state, connectionOf);
  if (screen?.carriesOn && (connection.kind === "idle" || connection.kind === "connecting")) return <LoadingConversation />;
  return screen?.incognito ? <IncognitoWelcome /> : <Welcome />;
}

const connectionOf = ({ connection }: AgentSessionStateValue) => ({ connection });

/** The way into voice mode, after the text. */
function TalkButton() {
  const screen = useContext(ChatScreenContext);
  return (
    <button aria-label="Talk to Juno" className="round-button talk" onClick={() => void screen?.talk()} type="button">
      <WaveformIcon />
    </button>
  );
}

const COMPONENTS: Partial<AgentSessionComponentFactory> = {
  AssistantMessage: JunoReply,
  EmptyView: Empty,
  ReplyActions: AIReplyActionsView,
};

const COMPOSER: Partial<MessageComposerFactory> = { TrailingComposerView: TalkButton };

/** Where a conversation's messages will be, while it opens: the shape of a question and its answer. */
function LoadingConversation() {
  return (
    <div aria-label="Loading the conversation" className="loading-conversation" role="status">
      <div className="skeleton skeleton-question" />
      <div className="skeleton skeleton-line" />
      <div className="skeleton skeleton-line" />
      <div className="skeleton skeleton-line short" />
      <div className="skeleton skeleton-question narrow" />
      <div className="skeleton skeleton-line" />
      <div className="skeleton skeleton-line short" />
    </div>
  );
}

function Welcome() {
  const hour = new Date().getHours();
  const part = hour < 12 ? "morning" : hour < 18 ? "afternoon" : "evening";
  return (
    <div className="welcome">
      <div className="welcome-icon" aria-hidden>
        ✦
      </div>
      <h2>
        Good {part}, {Assistant.user.name}
      </h2>
      <p>Ask me anything, show me a photo, or tap the waveform to talk.</p>
    </div>
  );
}

/** What an incognito chat shows before anything is said: what it keeps, which is nothing. */
function IncognitoWelcome() {
  return (
    <div className="welcome">
      <div className="welcome-icon" aria-hidden>
        ◌
      </div>
      <h2>Incognito chat</h2>
      <p>This chat won't be saved or listed, and Juno won't remember anything from it.</p>
    </div>
  );
}

export function WaveformIcon() {
  return (
    <svg aria-hidden height="18" viewBox="0 0 24 24" width="18">
      <path
        d="M4 10v4M8 6v12M12 3v18M16 7v10M20 10v4"
        fill="none"
        stroke="currentColor"
        strokeLinecap="round"
        strokeWidth="2"
      />
    </svg>
  );
}
