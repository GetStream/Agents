import type { AIToolCall } from "@stream-io/stream-agents/chat";

import { cx } from "../internal/utils.js";
import { useAgentStrings } from "../strings.js";
import { AIToolCallView } from "./AIToolCallView.js";

export type ToolCallsPanelProps = {
  readonly toolCalls: readonly AIToolCall[];
  /** Whether the rows show. A sign-in to retry shows either way. True by default. */
  readonly showToolCalls?: boolean | undefined;
  /** Retries a connector sign-in that expired or failed, offered on its row. */
  readonly onRetryAuthorization?: ((call: AIToolCall) => void) | undefined;
  readonly className?: string | undefined;
};

/**
 * Tool calls as rows: their timers tick while they run and stop once they end, and a sign-in that
 * expired or failed offers to try again.
 */
export const ToolCallsPanel = ({ className, onRetryAuthorization, showToolCalls = true, toolCalls }: ToolCallsPanelProps) => {
  const strings = useAgentStrings();
  const shown = showToolCalls ? toolCalls : toolCalls.filter((call) => call.authorization?.canRetry);
  if (!shown.length) {
    return null;
  }
  return (
    <div className={cx("str-agents__tool-calls", className)}>
      {shown.map((call) => (
        <div className="str-agents__tool-calls__row" key={call.id}>
          <AIToolCallView part={call} />
          {call.authorization?.canRetry && onRetryAuthorization && (
            <button
              className="str-agents__button str-agents__button--secondary str-agents__tool-calls__retry"
              onClick={() => onRetryAuthorization(call)}
              type="button"
            >
              {strings.tryAgain}
            </button>
          )}
        </div>
      ))}
    </div>
  );
};
