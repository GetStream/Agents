import type { ComponentProps } from "react";
import SyntaxHighlighter from "react-syntax-highlighter/dist/esm/prism-async-light.js";

import { cx } from "../internal/utils.js";

const Pre = ({ className, ...props }: ComponentProps<"pre">) => (
  <pre className={cx("str-agents__syntax-highlighter-pre", className)} {...props} />
);

// The highlighter's own colors are left out: the stylesheet colors its tokens.
const Code = ({ className, style: _style, ...props }: ComponentProps<"code">) => (
  <code className={cx("str-agents__syntax-highlighter-code", className)} {...props} />
);

/**
 * A code block, highlighted. Loaded only once a reply shows one, as are the languages it reads,
 * each the first time a block is written in it.
 */
const CodeHighlighter = ({ code, language }: { code: string; language: string }) => (
  <SyntaxHighlighter CodeTag={Code} PreTag={Pre} language={language} showLineNumbers useInlineStyles={false}>
    {code}
  </SyntaxHighlighter>
);

export default CodeHighlighter;
