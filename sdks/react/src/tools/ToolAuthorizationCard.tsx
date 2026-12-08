import type { AIToolAuthorization } from "@stream-io/stream-agents/chat";

import { IconLoading } from "../icons.js";
import { cx } from "../internal/utils.js";
import { type AgentStrings, useAgentStrings } from "../strings.js";

export type ToolAuthorizationCardProps = {
  readonly authorization: AIToolAuthorization;
  readonly onConnect: () => void;
  readonly onDecline: () => void;
  readonly className?: string | undefined;
};

const outcomeOf = (authorization: AIToolAuthorization, strings: AgentStrings) => {
  switch (authorization.status) {
    case undefined:
      return undefined;
    case "connected":
      return strings.connectedTo(authorization.providerName ?? authorization.title);
    case "declined":
      return strings.notConnected;
    case "expired":
      return strings.signInExpired;
    default:
      return strings.signInDidntComplete;
  }
};

/**
 * Asks the person to sign in at the provider a connector's call needs, such as "Connect Linear",
 * with a Connect and a Not now button. Once the sign-in is over it says how it ended.
 */
export const ToolAuthorizationCard = ({ authorization, className, onConnect, onDecline }: ToolAuthorizationCardProps) => {
  const strings = useAgentStrings();
  const open = authorization.status === undefined;
  const outcome = outcomeOf(authorization, strings);
  return (
    <div
      aria-busy={authorization.isSending}
      className={cx(
        "str-agents__tool-authorization-card",
        authorization.status && `str-agents__tool-authorization-card--${authorization.status}`,
        className,
      )}
      role="group"
    >
      <div className="str-agents__tool-approval-card__text">
        <div className="str-agents__tool-approval-card__title">{authorization.title}</div>
        {authorization.message && <div className="str-agents__tool-approval-card__message">{authorization.message}</div>}
      </div>
      {outcome && (
        <div className="str-agents__tool-authorization-card__outcome" role="status">
          {outcome}
        </div>
      )}
      {open && (
        <div className="str-agents__tool-approval-card__actions">
          <button
            className="str-agents__button str-agents__button--primary"
            disabled={authorization.isSending || !authorization.url}
            onClick={onConnect}
            type="button"
          >
            {authorization.isSending ? strings.connectingAccount : (authorization.connectTitle ?? strings.connect)}
          </button>
          <button
            className="str-agents__button str-agents__button--secondary"
            disabled={authorization.isSending}
            onClick={onDecline}
            type="button"
          >
            {authorization.declineTitle ?? strings.notNow}
          </button>
          {authorization.isSending && (
            <span className="str-agents__spinner">
              <IconLoading />
            </span>
          )}
        </div>
      )}
      {authorization.failed && (
        <div className="str-agents__tool-approval-card__failure" role="alert">
          {strings.signInCouldntOpen}
        </div>
      )}
    </div>
  );
};
