import type { ReasoningPart } from "@stream-io/stream-agents/chat";
import { memo, type ReactNode, useEffect, useId, useRef, useState } from "react";
import { formatMinutesAndSeconds, useNow } from "@stream-io/stream-agents/react";

import { IconAIReasoning, IconChevronRight } from "../icons.js";
import { cx } from "../internal/utils.js";
import { AIMarkdown } from "../markdown/AIMarkdown.js";
import { useAgentStrings } from "../strings.js";
import { FINISHED_REASONING_SHOWN_MS, useAIThinkingTurn } from "./thinkingClock.js";

/** Splits reasoning at blank lines. It only grows at its end, so a paragraph's position is a stable identity. */
export const splitReasoningParagraphs = (text: string): string[] =>
  text
    .split("\n\n")
    .map((paragraph) => paragraph.trim())
    .filter(Boolean);

// A heading reads as a bold line, since a paragraph of thinking has no document to structure.
const headingsAsBold = (paragraph: string) =>
  paragraph
    .split("\n")
    .map((line) => {
      const heading = /^ *#+\s*(.*)$/.exec(line)?.[1]?.trim();
      return heading ? `**${heading}**` : line;
    })
    .join("\n");

const ReasoningParagraph = memo(({ text }: { text: string }) => (
  <div className="str-agents__reasoning__paragraph">
    <AIMarkdown>{headingsAsBold(text)}</AIMarkdown>
  </div>
));
ReasoningParagraph.displayName = "ReasoningParagraph";

// Reveals text that grows a little at a time, a sixth of the backlog every frame at 30 fps, as new
// thoughts arrive about that often. Text that is replaced, or not animated, shows at once.
const useTextReveal = (text: string, animated: boolean) => {
  const [shown, setShown] = useState(text);
  const shownRef = useRef(text);
  const targetRef = useRef(text);
  useEffect(() => {
    const grows = animated && text.startsWith(shownRef.current);
    targetRef.current = text;
    if (!grows) {
      shownRef.current = text;
      setShown(text);
      return;
    }
    const timer = setInterval(() => {
      const target = targetRef.current;
      const current = shownRef.current;
      if (current.length >= target.length) {
        clearInterval(timer);
        return;
      }
      let end = current.length + Math.max(1, Math.floor((target.length - current.length) / 6));
      // Never split a surrogate pair.
      const code = target.charCodeAt(end - 1);
      if (code >= 0xd800 && code <= 0xdbff) {
        end += 1;
      }
      shownRef.current = target.slice(0, end);
      setShown(shownRef.current);
    }, 1000 / 30);
    return () => clearInterval(timer);
  }, [animated, text]);
  return shown;
};

const ReasoningPanel = ({ id, isLive, maxHeight, text }: { id: string; isLive: boolean; maxHeight: number; text: string }) => {
  const shown = useTextReveal(text, isLive);
  const scrollerRef = useRef<HTMLDivElement>(null);
  // Whether the reader is at the end, so new thoughts keep them there. A finished trace opens at its start.
  const following = useRef(isLive);
  const [overflowing, setOverflowing] = useState(false);
  useEffect(() => {
    const scroller = scrollerRef.current;
    if (!scroller) {
      return;
    }
    setOverflowing(scroller.scrollHeight > scroller.clientHeight + 1);
    if (following.current) {
      scroller.scrollTop = scroller.scrollHeight;
    }
  }, [shown]);
  return (
    <div
      className={cx("str-agents__reasoning__scroller", overflowing && "str-agents__reasoning__scroller--overflowing")}
      id={id}
      onScroll={(event) => {
        const scroller = event.currentTarget;
        following.current = scroller.scrollTop + scroller.clientHeight >= scroller.scrollHeight - 24;
      }}
      ref={scrollerRef}
      style={{ maxHeight }}
      tabIndex={overflowing ? 0 : undefined}
    >
      {splitReasoningParagraphs(shown).map((paragraph, index) => (
        <ReasoningParagraph key={index} text={paragraph} />
      ))}
    </div>
  );
};

export type StreamingReasoningViewProps = {
  /** A round of the model's thinking, whose text, summary and duration it shows. */
  readonly part?: ReasoningPart | undefined;
  /** The thinking so far, in place of `part.text`. Blank lines separate paragraphs. */
  readonly text?: string | undefined;
  /** Whether the model is still thinking. `part.isStreaming` by default. */
  readonly isThinking?: boolean | undefined;
  /** How long the model thought, in seconds, in place of `part.durationMs`. */
  readonly duration?: number | undefined;
  /** A one-line summary beside the header once done, in place of `part.summary`. */
  readonly summary?: string | undefined;
  /** When the thinking began (`Date.now()`), for a header that counts from before it showed. */
  readonly since?: number | undefined;
  /** Whether the reasoning is open once the model is done. False by default. */
  readonly initiallyExpanded?: boolean | undefined;
  /** Whether the reasoning is open while the model thinks. True by default. */
  readonly showsLiveReasoning?: boolean | undefined;
  /** How tall the reasoning grows, in pixels, before it scrolls. 260 by default. */
  readonly maxExpandedHeight?: number | undefined;
  /** A note under the open reasoning, such as how long it is kept. */
  readonly footnote?: ReactNode | undefined;
  readonly className?: string | undefined;
};

const opensByDefault = (isThinking: boolean, showsLiveReasoning: boolean, initiallyExpanded: boolean) =>
  isThinking ? showsLiveReasoning : initiallyExpanded;

/**
 * A round of the model's thinking: a header that counts the seconds while it thinks ("Thinking…
 * 7s") and says how long it thought once done ("Thought for 12s"), over the thinking itself,
 * which streams into view while the model thinks and folds away when it is done. Clicking the
 * header opens or folds it. In a `MessageList` that showed the agent thinking, the reply's first
 * round takes over that thinking: its seconds count from when the question was asked.
 */
export const StreamingReasoningView = ({
  className,
  duration: durationProp,
  footnote,
  initiallyExpanded = false,
  isThinking: isThinkingProp,
  maxExpandedHeight = 260,
  part,
  showsLiveReasoning = true,
  since,
  summary: summaryProp,
  text: textProp,
}: StreamingReasoningViewProps) => {
  const strings = useAgentStrings();
  const panelId = `str-agents__reasoning-${useId()}`;
  const turn = useAIThinkingTurn();
  const text = textProp ?? part?.text ?? part?.summary ?? "";
  const isThinking = isThinkingProp ?? part?.isStreaming ?? false;
  const ownDuration = durationProp ?? (part?.durationMs !== undefined ? part.durationMs / 1000 : undefined);
  const summary = summaryProp ?? part?.summary;
  // The turn whose thinking this round takes over, when it is the first round of a turn that was
  // seen thinking.
  const thinkingTurn =
    part && turn && turn.firstStepId === part.id && turn.clock.start(turn.key) !== undefined ? turn : undefined;
  const clock = thinkingTurn?.clock;
  const turnKey = thinkingTurn?.key;

  useEffect(() => {
    if (isThinking && clock && turnKey !== undefined) {
      clock.firstStepStreams(turnKey);
    }
  }, [clock, isThinking, turnKey]);

  // What the reader chose by clicking the header. Until they do, the reasoning is open while the
  // model thinks and folded once it is done.
  const [choice, setChoice] = useState<boolean | null>(null);
  const [open, setOpen] = useState(() => opensByDefault(isThinking, showsLiveReasoning, initiallyExpanded));
  const [thinkingSince, setThinkingSince] = useState(() => since ?? Date.now());
  const [thoughtFor, setThoughtFor] = useState<number>();
  // A first round that arrived done, with the answer, shows its thinking before it folds: the
  // model sent none of it while it thought.
  const [showsFinished] = useState(
    () => !isThinking && text !== "" && !!thinkingTurn && thinkingTurn.clock.showsFirstStep(thinkingTurn.key),
  );
  useEffect(() => {
    if (!showsFinished) {
      return;
    }
    setOpen(true);
    const timer = setTimeout(() => setOpen(false), FINISHED_REASONING_SHOWN_MS);
    return () => clearTimeout(timer);
  }, [showsFinished]);

  const wasThinking = useRef(isThinking);
  useEffect(() => {
    if (wasThinking.current === isThinking) {
      return;
    }
    wasThinking.current = isThinking;
    if (isThinking) {
      setThinkingSince(Date.now());
    } else {
      if (clock && turnKey !== undefined) {
        clock.firstStepDone(turnKey, ownDuration);
      }
      setThoughtFor(Math.max(ownDuration ?? 0, (Date.now() - thinkingSince) / 1000));
    }
    setOpen(choice ?? opensByDefault(isThinking, showsLiveReasoning, initiallyExpanded));
  }, [choice, clock, initiallyExpanded, isThinking, ownDuration, showsLiveReasoning, thinkingSince, turnKey]);

  const start = since ?? (thinkingTurn ? thinkingTurn.clock.start(thinkingTurn.key) : undefined);
  const now = useNow(isThinking);
  const elapsed = Math.max(ownDuration ?? 0, (now - (start ?? thinkingSince)) / 1000);
  const measured = !isThinking && thinkingTurn ? thinkingTurn.clock.durationOfFirstStep(thinkingTurn.key, ownDuration) : undefined;
  const thought = measured ?? ownDuration ?? thoughtFor;
  const title = isThinking
    ? elapsed >= 1
      ? strings.thinkingFor(formatMinutesAndSeconds(elapsed))
      : strings.thinking
    : thought !== undefined
      ? strings.thoughtFor(formatMinutesAndSeconds(Math.max(1, thought)))
      : strings.thoughtProcess;
  // Live reasoning is open before any of it arrives, but there is nothing to show until then.
  const expanded = open && text !== "";

  return (
    <div
      className={cx(
        "str-agents__reasoning",
        isThinking && "str-agents__reasoning--thinking",
        expanded && "str-agents__reasoning--expanded",
        className,
      )}
    >
      <button
        aria-controls={text ? panelId : undefined}
        aria-expanded={expanded}
        className="str-agents__reasoning__header"
        onClick={() => {
          setChoice(!expanded);
          setOpen(!expanded);
        }}
        type="button"
      >
        <span className="str-agents__reasoning__icon">
          <IconAIReasoning />
        </span>
        <span className={cx("str-agents__reasoning__title", isThinking && "str-agents__shimmer")}>{title}</span>
        {summary && !isThinking && !expanded && <span className="str-agents__reasoning__summary">{summary}</span>}
        <span className="str-agents__reasoning__disclosure">
          <IconChevronRight />
        </span>
      </button>
      {text !== "" && (
        // Folding shrinks the panel in place, so what sits below glides up with it.
        <div aria-hidden={!expanded} className="str-agents__reasoning__fold" data-open={expanded}>
          <div className="str-agents__reasoning__fold-inner">
            <ReasoningPanel id={panelId} isLive={isThinking} maxHeight={maxExpandedHeight} text={text} />
            {footnote && !isThinking && (choice === true || initiallyExpanded) && (
              <div className="str-agents__reasoning__footnote">{footnote}</div>
            )}
          </div>
        </div>
      )}
    </div>
  );
};

export type AIThinkingViewProps = {
  /** When the thinking began (`Date.now()`). In a `MessageList`, when the question was asked. */
  readonly since?: number | undefined;
  readonly className?: string | undefined;
};

/**
 * The agent thinking before its reply shows anything: a header that counts the seconds. In a
 * `MessageList`, the reply's first round of thinking takes over its seconds.
 */
export const AIThinkingView = ({ className, since }: AIThinkingViewProps) => {
  const turn = useAIThinkingTurn();
  return (
    <StreamingReasoningView
      className={cx("str-agents__thinking", className)}
      isThinking
      since={since ?? (turn ? turn.clock.start(turn.key) : undefined)}
      text=""
    />
  );
};
