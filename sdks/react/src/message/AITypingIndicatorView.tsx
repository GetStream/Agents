import { cx } from "../internal/utils.js";

export type AITypingIndicatorViewProps = {
  /** What the agent is doing, such as "Working on your calendar". */
  readonly text: string;
  readonly className?: string | undefined;
};

/** A label followed by three pulsing dots, for what the agent is doing while its reply shows nothing new. */
export const AITypingIndicatorView = ({ className, text }: AITypingIndicatorViewProps) => (
  <div aria-live="polite" className={cx("str-agents__typing-indicator", className)} role="status">
    <span className="str-agents__typing-indicator__text">{text}</span>
    <span aria-hidden className="str-agents__typing-indicator__dots">
      <span className="str-agents__typing-indicator__dot" />
      <span className="str-agents__typing-indicator__dot" />
      <span className="str-agents__typing-indicator__dot" />
    </span>
  </div>
);
