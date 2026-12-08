import type {
  AgentSessionState,
  AIMessage,
  AIToolAuthorization,
  AIToolCall,
  MessageAttachment,
  MessagePart,
  MessageRating,
  MessageRole,
  OtherPart,
} from "@stream-io/stream-agents/chat";
import { type ComponentType, createContext, type ReactNode, useContext, useMemo } from "react";

import { MessageComposer, type MessageComposerProps } from "../composer/MessageComposer";
import { SuggestionsView, type SuggestionsViewProps } from "../composer/SuggestionsView";
import { AIMessageAttachmentView } from "../message/AIMessageAttachmentView";
import { UnsupportedPartView } from "../message/AIMessagePartView";
import { AssistantMessageItem } from "../message/AssistantMessageItem";
import { UserMessageItem } from "../message/UserMessageItem";
import { ToolAuthorizationCard } from "../tools/ToolAuthorizationCard";
import { MessageList, type MessageListProps } from "./MessageList";
import {
  DefaultSessionConnectingState,
  DefaultSessionEmptyState,
  DefaultSessionFooter,
  type DefaultSessionFooterProps,
  OfflineBanner,
  type OfflineBannerProps,
  SessionErrorState,
  type SessionErrorStateProps,
} from "./SessionStates";

/** Which of a question's or a reply's versions shows, with how to show the others. */
export type BranchSwitch = {
  /** The version shown, from 1. */
  readonly index: number;
  readonly count: number;
  /** Shows the version before, or undefined at the first and while it can't. */
  readonly onPrevious: (() => void) | undefined;
  /** Shows the version after, or undefined at the last and while it can't. */
  readonly onNext: (() => void) | undefined;
};

/** What the `UserMessage` slot renders: a message the person sent, or their question on its way. */
export type UserMessageParams = {
  /** The message. For a question on its way, its `isPending` is true. */
  readonly message: AIMessage;
  readonly text: string;
  readonly attachments: readonly MessageAttachment[];
  /** Which of the question's versions shows, when the person edited it. */
  readonly branch?: BranchSwitch | undefined;
  /**
   * Asks the question again as the person's new text: there while the message can be edited
   * (`MessageListActions` with `edit`). `UserMessageItem` edits it in the list's composer.
   */
  readonly onEdit?: ((text: string) => void) | undefined;
};

/** What the `AssistantMessage` slot renders: a reply of the agent's. */
export type AssistantMessageParams = {
  readonly message: AIMessage;
  /** The reply's words, or `""` while the UI the agent wrote shows in their place. */
  readonly text: string;
  readonly isGenerating: boolean;
  /** Its parts, in order: rounds of thinking, tool calls, its text, its UI and its sources. */
  readonly parts: readonly MessagePart[];
  readonly attachments: readonly MessageAttachment[];
  /** The conversation, which answers the questions of its tool calls. */
  readonly state: AgentSessionState | undefined;
  /** The UI the agent wrote for the reply, when the list's `ui` host shows it, in place of its text. */
  readonly generatedUI?: ReactNode | undefined;
  /** Whether passive tool call rows show. Approvals and sign-ins show either way. */
  readonly showToolCalls?: boolean | undefined;
  /**
   * Called when the reply's text starts or stops being typed out: its actions wait until it is
   * done. A view that never calls it has its actions shown once the reply is finished.
   */
  readonly onWritingChange?: ((isWriting: boolean) => void) | undefined;
  /** Answers a tool call's question. `state.decideTool` by default. */
  readonly onDecideTool?: ((toolCallId: string, allowed: boolean) => void) | undefined;
  /** Starts a connector's sign-in. `state.connectTool` by default. */
  readonly onConnectTool?: ((toolCallId: string) => void) | undefined;
  /** Declines a connector's sign-in. `state.declineToolAuthorization` by default. */
  readonly onDeclineAuthorization?: ((toolCallId: string) => void) | undefined;
  /** Retries a sign-in that expired or failed. `state.retryToolAuthorization` by default. */
  readonly onRetryAuthorization?: ((call: AIToolCall) => void) | undefined;
};

/** What the `Attachment` slot renders: one of a message's attachments. */
export type AttachmentParams = {
  readonly attachment: MessageAttachment;
  readonly role: MessageRole;
};

/** What a reply offers besides copying and sharing it, for `AIReplyActionsView`. */
export type AIReplyActions = {
  /** How the person rated the reply, if they did. */
  readonly rating: MessageRating | undefined;
  /** Asks the agent for a new reply in its place. */
  readonly onRegenerate: (() => void) | undefined;
  /** Rates the reply, or takes the rating back with null. */
  readonly onRate: ((rating: MessageRating | null) => void) | undefined;
  /** Which of the reply's versions shows, when it was written again. */
  readonly branch: BranchSwitch | undefined;
};

/** What the `ReplyActions` slot renders: the actions under a finished reply. */
export type ReplyActionsParams = {
  readonly message: AIMessage;
  readonly text: string;
  /** Whether it is the reply that ends the conversation. */
  readonly isLatestReply: boolean;
  /** What the list offers for it, from its `actions`, or undefined when it offers nothing. */
  readonly actions: AIReplyActions | undefined;
};

/** What the `ToolAuthorization` slot renders: the sign-in a connector's call waits for. */
export type ToolAuthorizationParams = {
  readonly call: AIToolCall;
  readonly authorization: AIToolAuthorization;
  readonly onConnect: () => void;
  readonly onDecline: () => void;
};

/** What the `OtherPart` slot renders: a part of a reply this package does not read. */
export type OtherPartParams = {
  readonly part: OtherPart;
  readonly message: AIMessage;
};

/** What the `ConnectionFailedView` slot renders: why the session could not be opened. */
export type ConnectionFailedParams = SessionErrorStateProps;

/**
 * The views of `AgentSessionView` and `MessageList`, one per slot: the counterpart of iOS's
 * `AgentSessionComponentFactory`. Pass the slots to change as `componentFactory`; the rest are
 * `DefaultAgentSessionComponentFactory`'s. `ReplyActions` renders nothing by default: pass
 * `AIReplyActionsView`, or your own, to show actions under replies.
 *
 * ```tsx
 * <AgentSessionView state={state} componentFactory={{ ReplyActions: AIReplyActionsView }} />
 * ```
 */
export type AgentSessionComponentFactory = {
  readonly TopBar: ComponentType<{ readonly hasMessages: boolean }>;
  readonly EmptyView: ComponentType;
  readonly ConnectingView: ComponentType;
  readonly ConnectionFailedView: ComponentType<ConnectionFailedParams>;
  readonly OfflineBanner: ComponentType<OfflineBannerProps>;
  readonly Footer: ComponentType<DefaultSessionFooterProps>;
  readonly SuggestionsView: ComponentType<SuggestionsViewProps>;
  readonly MessageList: ComponentType<MessageListProps>;
  /**
   * Where the person writes. `AgentSessionView` hands it the suggestions as its `header`, to ride
   * the keyboard with it: one of your own shows them only where it renders `header`.
   */
  readonly MessageComposer: ComponentType<MessageComposerProps>;
  readonly UserMessage: ComponentType<UserMessageParams>;
  readonly AssistantMessage: ComponentType<AssistantMessageParams>;
  readonly Attachment: ComponentType<AttachmentParams>;
  readonly ReplyActions: ComponentType<ReplyActionsParams>;
  readonly ToolAuthorization: ComponentType<ToolAuthorizationParams>;
  readonly OtherPart: ComponentType<OtherPartParams>;
};

const Nothing = () => null;

// Each default is a function that names its view when it renders, not when this module loads:
// the views read the factory too, so they import this module, and it them.
/** The views `AgentSessionView` and `MessageList` show unless told otherwise. */
export const DefaultAgentSessionComponentFactory: AgentSessionComponentFactory = Object.freeze({
  TopBar: Nothing,
  EmptyView: () => <DefaultSessionEmptyState />,
  ConnectingView: () => <DefaultSessionConnectingState />,
  ConnectionFailedView: (props: ConnectionFailedParams) => <SessionErrorState {...props} />,
  OfflineBanner: (props: OfflineBannerProps) => <OfflineBanner {...props} />,
  Footer: (props: DefaultSessionFooterProps) => <DefaultSessionFooter {...props} />,
  SuggestionsView: (props: SuggestionsViewProps) => <SuggestionsView {...props} />,
  MessageList: (props: MessageListProps) => <MessageList {...props} />,
  MessageComposer: (props: MessageComposerProps) => <MessageComposer {...props} />,
  UserMessage: (props: UserMessageParams) => <UserMessageItem {...props} />,
  AssistantMessage: (props: AssistantMessageParams) => <AssistantMessageItem {...props} />,
  Attachment: (props: AttachmentParams) => <AIMessageAttachmentView {...props} />,
  ReplyActions: Nothing,
  ToolAuthorization: ({ authorization, onConnect, onDecline }: ToolAuthorizationParams) => (
    <ToolAuthorizationCard authorization={authorization} onConnect={onConnect} onDecline={onDecline} />
  ),
  OtherPart: (props: OtherPartParams) => <UnsupportedPartView {...props} />,
});

const ComponentFactoryContext = createContext<AgentSessionComponentFactory | undefined>(undefined);

/** The views of the nearest `AgentSessionView` or `MessageList`, else the defaults. */
export const useComponentFactory = (): AgentSessionComponentFactory =>
  useContext(ComponentFactoryContext) ?? DefaultAgentSessionComponentFactory;

/** Hands the views inside it `componentFactory`'s slots, over those of the factory above. */
export const ComponentFactoryProvider = ({
  children,
  componentFactory,
}: {
  children?: ReactNode;
  componentFactory: Partial<AgentSessionComponentFactory> | undefined;
}) => {
  const outer = useComponentFactory();
  const merged = useMemo(
    () => (componentFactory ? { ...outer, ...componentFactory } : outer),
    [outer, componentFactory],
  );
  return <ComponentFactoryContext.Provider value={merged}>{children}</ComponentFactoryContext.Provider>;
};
