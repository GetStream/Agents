import { useEffect, useRef, useState } from "react";

import type { AIUIMediaURL } from "../generative-ui/AIUIMedia.js";
import { cx } from "../internal/utils.js";
import { AIMarkdown, type AIMarkdownCodeBlocks, type AIMarkdownCodeHighlighter } from "../markdown/AIMarkdown.js";

// However much of the answer has arrived is written out within this, so the text on screen is
// never far behind the agent: a long chunk is typed fast, a trickle at the pace it comes.
const CATCH_UP_MS = 400;
// One frame, the step of the pace.
const FRAME_MS = 16;

/**
 * The part of `text` written out so far. Text that grows is typed out from where it was; text
 * there from the start, such as a reply loaded from history, shows at once.
 */
const useTypedText = (text: string) => {
  const [written, setWritten] = useState(text.length);
  const cursor = useRef(text.length);
  useEffect(() => {
    if (cursor.current > text.length) {
      // Replaced by a shorter text: there is nothing past its end to keep.
      cursor.current = text.length;
      setWritten(text.length);
    }
    if (cursor.current >= text.length) {
      return;
    }
    // Enough letters a frame to write what is behind in CATCH_UP_MS, kept until more arrives.
    const step = Math.max(1, Math.ceil(((text.length - cursor.current) * FRAME_MS) / CATCH_UP_MS));
    const timer = setInterval(() => {
      if (cursor.current >= text.length) {
        clearInterval(timer);
        return;
      }
      cursor.current = Math.min(text.length, cursor.current + step);
      setWritten(cursor.current);
    }, FRAME_MS);
    return () => clearInterval(timer);
  }, [text]);
  return text.slice(0, written);
};

export type StreamingMessageViewProps = {
  /** The text in Markdown. What it gains after it first shows is typed out. */
  readonly text: string;
  readonly codeBlocks?: AIMarkdownCodeBlocks | undefined;
  readonly codeHighlighter?: AIMarkdownCodeHighlighter | undefined;
  /** Which images load, as `AIMarkdown`'s `imageUrl`. None by default: each shows as a link. */
  readonly imageUrl?: AIUIMediaURL | undefined;
  readonly className?: string | undefined;
};

/** A reply's text as Markdown, typed out as it streams in. */
export const StreamingMessageView = ({ className, codeBlocks, codeHighlighter, imageUrl, text }: StreamingMessageViewProps) => {
  const typed = useTypedText(text);
  return (
    <div className={cx("str-agents__streaming-message", className)}>
      <AIMarkdown codeBlocks={codeBlocks} codeHighlighter={codeHighlighter} imageUrl={imageUrl}>
        {typed}
      </AIMarkdown>
    </div>
  );
};
