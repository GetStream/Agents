import { cx } from "../internal/utils.js";
import { useAgentStrings } from "../strings.js";

export type SuggestionsViewProps = {
  /** Starters for a conversation, such as "What's on my calendar today?". */
  readonly suggestions: readonly string[];
  /** Called with the suggestion the person picked, such as to ask it. */
  readonly onSuggestionTap: (suggestion: string) => void;
  readonly className?: string | undefined;
};

/** A row of starters for an empty conversation. Picking one hands its text on. */
export const SuggestionsView = ({ className, onSuggestionTap, suggestions }: SuggestionsViewProps) => {
  const strings = useAgentStrings();
  if (!suggestions.length) {
    return null;
  }
  return (
    <div aria-label={strings.suggestions} className={cx("str-agents__suggestions", className)} role="group">
      {suggestions.map((suggestion) => (
        <button className="str-agents__suggestions__item" key={suggestion} onClick={() => onSuggestionTap(suggestion)} type="button">
          {suggestion}
        </button>
      ))}
    </div>
  );
};
