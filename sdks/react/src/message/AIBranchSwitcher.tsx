import { IconChevronLeft, IconChevronRight } from "../icons.js";
import { cx } from "../internal/utils.js";
import type { BranchSwitch } from "../session/AgentSessionComponentFactory.js";
import { useAgentStrings } from "../strings.js";

export type AIBranchSwitcherProps = BranchSwitch & { readonly className?: string | undefined };

/**
 * ‹ i/n ›: which version of a message shows, with arrows to the previous and the next one, each
 * disabled at its end. Renders nothing while there is one version.
 */
export const AIBranchSwitcher = ({ className, count, index, onNext, onPrevious }: AIBranchSwitcherProps) => {
  const strings = useAgentStrings();
  if (!(count > 1)) {
    return null;
  }
  return (
    <div aria-label={strings.versionOf(index, count)} className={cx("str-agents__branch-switcher", className)} role="group">
      <button
        aria-label={strings.previousVersion}
        className="str-agents__branch-switcher__button"
        disabled={!onPrevious || index <= 1}
        onClick={onPrevious}
        title={strings.previousVersion}
        type="button"
      >
        <IconChevronLeft />
      </button>
      <span aria-hidden className="str-agents__branch-switcher__position">
        {index}/{count}
      </span>
      <button
        aria-label={strings.nextVersion}
        className="str-agents__branch-switcher__button"
        disabled={!onNext || index >= count}
        onClick={onNext}
        title={strings.nextVersion}
        type="button"
      >
        <IconChevronRight />
      </button>
    </div>
  );
};
