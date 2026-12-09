// The views of a conversation with an agent in React Native, on `AgentSessionState` from
// `@stream-io/stream-agents/chat`: the counterpart of iOS's StreamAgentsUI.

export { AgentSessionView, type AgentSessionViewProps } from "./session/AgentSessionView";
export { useAgentSessionState } from "./session/useAgentSessionState";
export {
  type AgentSessionComponentFactory,
  type AIReplyActions,
  type AssistantMessageParams,
  type AttachmentParams,
  type BranchSwitch,
  ComponentFactoryProvider,
  type ConnectionFailedParams,
  DefaultAgentSessionComponentFactory,
  type OtherPartParams,
  type ReplyActionsParams,
  type ToolAuthorizationParams,
  useComponentFactory,
  type UserMessageParams,
} from "./session/AgentSessionComponentFactory";
export {
  MessageList,
  type MessageListAction,
  type MessageListActions,
  type MessageListProps,
} from "./session/MessageList";
export {
  DefaultSessionConnectingState,
  DefaultSessionEmptyState,
  DefaultSessionFooter,
  type DefaultSessionFooterProps,
  OfflineBanner,
  type OfflineBannerProps,
  SessionErrorState,
  type SessionErrorStateProps,
  type SessionFailure,
} from "./session/SessionStates";

export { UserMessageItem, type UserMessageItemProps } from "./message/UserMessageItem";
export { AssistantMessageItem, type AssistantMessageItemProps } from "./message/AssistantMessageItem";
export { AIMessagePartView, type AIMessagePartViewProps, UnsupportedPartView } from "./message/AIMessagePartView";
export { AIBranchSwitcher, type AIBranchSwitcherProps } from "./message/AIBranchSwitcher";
export { AIMessageAttachmentView, type AIMessageAttachmentViewProps } from "./message/AIMessageAttachmentView";
export { AIReplyActionsView, type AIReplyActionsViewProps } from "./message/AIReplyActionsView";
export { AITypingIndicatorView, type AITypingIndicatorViewProps } from "./message/AITypingIndicatorView";
export { SourcesRow, type SourcesRowProps } from "./message/SourcesRow";
export {
  StreamingMessageView,
  type StreamingMessageViewProps,
  type StreamingMessageViewRef,
} from "./message/StreamingMessageView";

export { AIToolCallView, type AIToolCallViewProps } from "./tools/AIToolCallView";
export { ToolApprovalCard, type ToolApprovalCardProps } from "./tools/ToolApprovalCard";
export { ToolAuthorizationCard, type ToolAuthorizationCardProps } from "./tools/ToolAuthorizationCard";
export { ToolCallsPanel, type ToolCallsPanelProps } from "./tools/ToolCallsPanel";
export {
  authSessionSignIn,
  type AuthSessionSignInOptions,
  ConnectorSignInError,
  type ConnectorSignInResult,
  type ConnectorSignInStatus,
  readConnectorSignInResult,
} from "./tools/authSessionSignIn";
export { AIClientIdentity } from "./tools/AIClientIdentity";

export {
  AIThinkingView,
  type AIThinkingViewProps,
  StreamingReasoningView,
  type StreamingReasoningViewProps,
} from "./reasoning/StreamingReasoningView";

export { AIMarkdown, type AIMarkdownProps } from "./markdown/AIMarkdown";
export type { ReplyMarkdownOptions } from "./message/ReplyMarkdown";
export type { MarkdownRules, MarkdownStyle } from "./markdown/types";
export { AIChart, type AIChartProps } from "./markdown/charts/AIChart";

export {
  AddAttachmentsButton,
  type ComposerInputParams,
  type ComposerInputTrailingParams,
  DefaultMessageComposerFactory,
  type LeadingComposerParams,
  MessageComposer,
  type MessageComposerFactory,
  MessageComposerInputView,
  type MessageComposerProps,
  type TrailingComposerParams,
} from "./composer/MessageComposer";
export {
  type ChatOption,
  type ComposerAttachment,
  type ComposerEditing,
  MessageComposerState,
  type MessageComposerStateValue,
  useMessageComposerState,
} from "./composer/MessageComposerState";
export {
  ChatOptionsList,
  type ChatOptionsListProps,
  type ComposerPickerParams,
  MessageComposerPickerView,
  SelectedChatOptionChip,
  type SelectedChatOptionChipProps,
  thinkHarderChatOption,
} from "./composer/ChatOptions";
export { SelectedAttachmentsRow, type SelectedAttachmentsRowProps } from "./composer/SelectedAttachmentsRow";
export { SuggestionsView, type SuggestionsViewProps } from "./composer/SuggestionsView";
export { SpeechToTextButton, type SpeechToTextButtonProps, type SpeechToTextError } from "./composer/SpeechToTextButton";

export * from "./dictation";

export * from "./generative-ui/index";

export { type AgentStrings, AgentStringsProvider, type AgentStringsProviderProps, defaultAgentStrings, useAgentStrings } from "./strings";
export {
  type AgentTheme,
  AgentThemeProvider,
  type AgentThemeProviderProps,
  type DeepPartial,
  defaultAgentTheme,
  mergeAgentTheme,
  useAgentTheme,
} from "./theme";
export { type AIIcon, type AIIconProps, type AIIcons, defaultAIIcons, useAIIcons } from "./icons";

// What this package hands on from the views' shared core, one file per area.
export * from "./shared/session";
export * from "./shared/reasoning";
export * from "./shared/message";
export * from "./shared/tools";
export * from "./shared/generative-ui";
export * from "./shared/composer";
