import { useMemo } from "react";
import { Text, type TextStyle, View } from "react-native";

import type { SingleASTNode } from "simple-markdown";

import type { MarkdownComponentProps, RuleRenderFunction } from "../types";

const hasNodeOfType = (content: unknown, type: string) =>
  Array.isArray(content) && content.some((node: SingleASTNode | null) => node?.type === type);

export const Paragraph = ({
  children,
  styles,
  node,
  state,
  paragraphNumberOfLines,
}: MarkdownComponentProps) => {
  const paragraphStyle = useMemo(() => {
    let style: TextStyle | (TextStyle | undefined)[] | undefined =
      (Array.isArray(node.content) ? node.content.length : 0) < 3 &&
      hasNodeOfType(node.content, "strong")
        ? styles.paragraphCenter
        : styles.paragraph;

    if (state.withinList) {
      style = [style, styles.noMargin];
    }

    return style;
  }, [node.content, state.withinList, styles.paragraph, styles.paragraphCenter, styles.noMargin]);

  return (
    <Text style={paragraphStyle} numberOfLines={paragraphNumberOfLines}>
      {children}
    </Text>
  );
};

export const ParagraphWithImage = ({ children, styles }: MarkdownComponentProps) => (
  <View style={styles.paragraphWithImage}>{children}</View>
);

export const renderParagraph: RuleRenderFunction = ({
  node,
  output,
  state,
  styles,
  paragraphNumberOfLines,
}) => {
  if (hasNodeOfType(node.content, "image")) {
    state.withinParagraphWithImage = true;

    return (
      <ParagraphWithImage key={state.key} node={node} output={output} state={state} styles={styles}>
        {output(node.content, state)}
      </ParagraphWithImage>
    );
  }

  return (
    <Paragraph
      key={state.key}
      node={node}
      output={output}
      state={state}
      styles={styles}
      paragraphNumberOfLines={paragraphNumberOfLines}
    >
      {output(node.content, state)}
    </Paragraph>
  );
};
