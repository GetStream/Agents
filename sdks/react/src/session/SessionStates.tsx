import type { AgentSessionState, AgentSessionStateValue, AIMessage, AIToolCall } from "@stream-io/stream-agents/chat";
import { useStateStore } from "@stream-io/stream-agents/react";

import { IconExclamationCircleFill, IconLoading } from "../icons.js";
import { cx } from "../internal/utils.js";
import { useAgentStrings } from "../strings.js";
import { ToolCallsPanel } from "../tools/ToolCallsPanel.js";

/** What `AgentSessionView` shows before any message is sent. */
export const DefaultSessionEmptyState = () => {
  const strings = useAgentStrings();
  return (
    <div className="str-agents__empty-state">
      <div className="str-agents__empty-state__title">{strings.emptyStateTitle}</div>
      <div className="str-agents__empty-state__message">{strings.emptyStateMessage}</div>
    </div>
  );
};

/** What `AgentSessionView` shows while the session opens. */
export const DefaultSessionConnectingState = () => {
  const strings = useAgentStrings();
  return (
    <div aria-live="polite" className="str-agents__connecting-state" role="status">
      <span className="str-agents__spinner">
        <IconLoading />
      </span>
      <span className="str-agents__connecting-state__text">{strings.connecting}</span>
    </div>
  );
};

/** Why a session could not be opened: `SessionConnectionState` when it is `failed`. */
export type SessionFailure = Extract<AgentSessionStateValue["connection"], { kind: "failed" }>;

export type SessionErrorStateProps = {
  readonly failed: SessionFailure;
  readonly onRetry: () => void;
};

/** Says why the session could not be opened, offline or not, with a button that tries again. */
export const SessionErrorState = ({ failed, onRetry }: SessionErrorStateProps) => {
  const strings = useAgentStrings();
  return (
    <div className="str-agents__session-error" role="alert">
      <span className="str-agents__session-error__icon">
        <IconExclamationCircleFill />
      </span>
      <div className="str-agents__session-error__title">
        {failed.isOffline ? strings.offlineTitle : strings.connectionFailedTitle}
      </div>
      <div className="str-agents__session-error__message">{failed.isOffline ? strings.offlineMessage : failed.message}</div>
      <button className="str-agents__button str-agents__button--primary" onClick={onRetry} type="button">
        {strings.retry}
      </button>
    </div>
  );
};

export type OfflineBannerProps = {
  readonly onRetry: () => void;
};

/** A line over the conversation while the device is offline, with a button that tries again. */
export const OfflineBanner = ({ onRetry }: OfflineBannerProps) => {
  const strings = useAgentStrings();
  return (
    <div className="str-agents__offline-banner" role="status">
      <span className="str-agents__offline-banner__text">{strings.offlineBanner}</span>
      <button className="str-agents__offline-banner__retry" onClick={onRetry} type="button">
        {strings.retry}
      </button>
    </div>
  );
};

/**
 * The live tool calls not yet on the latest reply. With `showToolCalls` false, only the sign-ins
 * that can be retried, which the person has to act on.
 */
export const unrenderedActiveToolCalls = (
  activeToolCalls: readonly AIToolCall[],
  messages: readonly AIMessage[],
  showToolCalls: boolean,
): AIToolCall[] => {
  const latest = messages[messages.length - 1];
  const rendered = new Set<string>();
  if (latest?.role === "assistant") {
    for (const part of latest.parts) {
      if (part.type === "tool") {
        rendered.add(part.call.id);
      }
    }
  }
  const pending = activeToolCalls.filter((call) => !rendered.has(call.id));
  return showToolCalls ? pending : pending.filter((call) => call.authorization?.canRetry);
};

export type DefaultSessionFooterProps = {
  readonly state: AgentSessionState;
  /** Whether passive tool call rows show. True by default. */
  readonly showToolCalls?: boolean | undefined;
};

const footerShown = ({ activeToolCalls, messages, status }: AgentSessionStateValue) => ({
  activeToolCalls,
  messages,
  status,
});

/**
 * What shows under the latest turn: what the agent is working on, its tool calls not yet on its
 * reply, and an error with a way to retry or dismiss it.
 */
export const DefaultSessionFooter = ({ showToolCalls = true, state }: DefaultSessionFooterProps) => {
  const strings = useAgentStrings();
  const { activeToolCalls, messages, status } = useStateStore(state.state, footerShown);
  const toolCalls = unrenderedActiveToolCalls(activeToolCalls, messages, showToolCalls);
  const label = status.kind === "thinking" ? status.label : undefined;
  if (!label && !toolCalls.length && status.kind !== "error") {
    return null;
  }
  return (
    <div className="str-agents__session-footer">
      {label && (
        <div className="str-agents__session-footer__working" role="status">
          <span className="str-agents__spinner">
            <IconLoading />
          </span>
          <span>{label}</span>
        </div>
      )}
      <ToolCallsPanel
        onRetryAuthorization={(call) => state.retryToolAuthorization(call)}
        showToolCalls
        toolCalls={toolCalls}
      />
      {status.kind === "error" && (
        <div className={cx("str-agents__session-footer__error")} role="alert">
          <span className="str-agents__session-footer__error-icon">
            <IconExclamationCircleFill />
          </span>
          <span className="str-agents__session-footer__error-text">{status.message}</span>
          {status.canRetry && (
            <button className="str-agents__session-footer__retry" onClick={() => state.retry()} type="button">
              {strings.retry}
            </button>
          )}
          <button className="str-agents__session-footer__dismiss" onClick={() => state.clearError()} type="button">
            {strings.dismiss}
          </button>
        </div>
      )}
    </div>
  );
};
