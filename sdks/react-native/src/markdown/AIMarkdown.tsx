import React, { useMemo } from "react";
import { View } from "react-native";

import SimpleMarkdown, {
  type OutputRules,
  type ParserRules,
  type ReactOutputRule,
} from "simple-markdown";

import { getLocalRules } from "./rules";
import { getLocalStyles } from "./styles";
import type { MarkdownRules, MarkdownStyle } from "./types";

import { useAgentTheme } from "../theme";

export type AIMarkdownProps = {
  /** The Markdown. */
  children: string;
  /** Opens a link the person pressed. May be async: a rejection is logged. */
  onLink?: (url: string) => void | Promise<void>;
  /** Rules of `simple-markdown` over the defaults, by name, such as to render a node your own way. */
  rules?: MarkdownRules;
  /** The most lines a paragraph shows. */
  paragraphNumberOfLines?: number;
};

const isPlainObject = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

/**
 * The sources merged into a new object, later over earlier: nested plain objects merge, anything
 * else, such as a rule's function, replaces. No source is changed.
 */
const mergeDeep = (...sources: (Record<string, unknown> | undefined)[]) => {
  const merged: Record<string, unknown> = {};
  for (const source of sources) {
    for (const [key, value] of Object.entries(source ?? {})) {
      if (value === undefined) continue;
      const current = merged[key];
      merged[key] =
        isPlainObject(value) && isPlainObject(current)
          ? mergeDeep(current, value)
          : isPlainObject(value)
            ? mergeDeep(value)
            : value;
    }
  }
  return merged;
};

const UnmemoizedAIMarkdown = ({
  children,
  onLink,
  paragraphNumberOfLines,
  rules: rulesProp,
}: AIMarkdownProps) => {
  const theme = useAgentTheme();

  const mergedStyles = useMemo(
    () => mergeDeep(getLocalStyles(theme), theme.markdown) as MarkdownStyle,
    [theme],
  );

  const localRules = useMemo(
    () =>
      mergeDeep(
        SimpleMarkdown.defaultRules as unknown as Record<string, unknown>,
        getLocalRules(mergedStyles, {
          ...(onLink ? { onLink } : {}),
          ...(paragraphNumberOfLines === undefined ? {} : { paragraphNumberOfLines }),
        }) as unknown as Record<string, unknown>,
        rulesProp as Record<string, unknown> | undefined,
      ) as unknown as ParserRules,
    [mergedStyles, onLink, rulesProp, paragraphNumberOfLines],
  );

  const parser = useMemo(() => SimpleMarkdown.parserFor(localRules), [localRules]);
  const renderer = useMemo(
    () => SimpleMarkdown.outputFor(localRules as unknown as OutputRules<ReactOutputRule>, "react"),
    [localRules],
  );

  const toRender = useMemo(() => {
    const blockSource = `${children ?? ""}\n\n`;
    return parser(blockSource, { inline: false });
  }, [children, parser]);

  const tree = useMemo(() => renderer(toRender), [renderer, toRender]);

  return <View style={mergedStyles.view}>{tree}</View>;
};

const areEqual = (previous: AIMarkdownProps, next: AIMarkdownProps) =>
  previous.children === next.children;

/**
 * Markdown as a reply shows it: headings, emphasis, lists, tables, quotes, links and code blocks,
 * highlighted, with a copy button, and a chart for a `mermaid` pie or a Vega-Lite spec in a
 * `json`, `vega-lite` or `chart` block, where the app has `victory-native` and Skia. Styled by the
 * theme's `markdown` section.
 */
export const AIMarkdown = React.memo(UnmemoizedAIMarkdown, areEqual);
