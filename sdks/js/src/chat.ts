/**
 * Stream Chat support for `session.chat()`, `AgentChat` and `AgentSessionState`.
 *
 * Uses the SDK's built-in lightweight Stream Chat v2 client (zero `stream-chat` dependency);
 * apps that already hold a `stream-chat` 9 or 10 client can still share it via `client.use({ chat })`.
 */

import { LiteChatClient } from "./chat-client.js";
import { registerChat } from "./stream.js";

registerChat(LiteChatClient, { major: 10 });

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
