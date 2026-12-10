import { lazy } from "react";

import type { AIMarkdownCodeHighlighter } from "./AIMarkdown.js";

/**
 * Highlights fenced code blocks lazily using the optional `react-syntax-highlighter` peer.
 * Pass to `AIMarkdownCodeProvider` or `AIMarkdown`'s `codeHighlighter` prop.
 */
export const AICodeHighlighter: AIMarkdownCodeHighlighter = lazy(() => import("./CodeHighlighter.js"));
