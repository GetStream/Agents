/**
 * Stream Chat for `session.chat()`, opted into by importing this once:
 *
 * ```ts
 * import "@stream-io/stream-agents/chat";
 * ```
 *
 * Its own entry point so `stream-chat` is resolved only for an app that asked for it.
 */

import * as streamChat from "stream-chat";

import { registerChat, type ChatConstructor, type ChatVersion } from "./stream.js";

// `version` is exported from stream-chat 10.0.2 on, and not at all by 9. Read through a plain
// object rather than as a named import, which 9 would fail to link and a bundler would warn on.
const installed: { readonly StreamChat: ChatConstructor; readonly version?: ChatVersion } = streamChat;

registerChat(installed.StreamChat, installed.version);

export { LiveUI } from "./live-ui.js";
export {
  AgentSessionState,
  type AIMessage,
  type AIToolApproval,
  type AIToolAuthorization,
  type AIToolCall,
  type AIToolCallStatus,
  type AgentSessionPreviewOptions,
  type AgentSessionStateOptions,
  type AgentSessionStateValue,
  previewMessage,
  type CreateAgentSession,
  type AgentSessionResponseOptions,
  type MessageAttachment,
  type MessageBranch,
  type MessagePart,
  type MessageRating,
  type MessageRole,
  type OtherPart,
  type ReasoningPart,
  type SessionConnectionState,
  type SourcePart,
  type TextPart,
  type ThinkingStatus,
  type ToolPart,
  type UIPart,
} from "./agent-session-state.js";
export {
  AgentChat,
  type AgentActivity,
  type AgentChatFailure,
  type AgentChatMessage,
  type AgentChatOptions,
  type AgentChatSendOptions,
  type AgentChatState,
  type OpenAgentSession,
  type ReasoningText,
} from "./agent-chat.js";
export {
  AGENT_ACTIVITY_STATES,
  agentChatTransport,
  type AgentChatTransportOptions,
  type AgentTransport,
  type AgentTransportActivity,
  type AgentTransportFeed,
  type AgentTransportRequest,
} from "./agent-chat-transport.js";
export { AgentBranchError, ConversationClosedError, ToolCallNotShownError } from "./errors/index.js";
