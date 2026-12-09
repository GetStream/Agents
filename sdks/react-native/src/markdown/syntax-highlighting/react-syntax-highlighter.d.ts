// react-syntax-highlighter ships no types, and @types/react-syntax-highlighter is not worth a
// dependency for the few files this package reads: these are its types, as far as it uses them.
declare module "react-syntax-highlighter" {
  import type { ComponentType, CSSProperties, ReactNode } from "react";

  export type RendererNode = {
    type: "element" | "text";
    value?: string | number | undefined;
    tagName?: string | ComponentType<Record<string, unknown>> | undefined;
    properties?: { className: unknown[]; style?: CSSProperties; [key: string]: unknown };
    children?: RendererNode[];
  };

  export type RendererProps = {
    rows: RendererNode[];
    stylesheet: Record<string, CSSProperties>;
    useInlineStyles: boolean;
  };

  export type SyntaxHighlighterProps = {
    language?: string | undefined;
    style?: Record<string, CSSProperties> | Record<string, CSSProperties>[] | undefined;
    children: string | string[];
    renderer?: ((props: RendererProps) => ReactNode) | undefined;
    PreTag?: ComponentType<{ children?: ReactNode }> | undefined;
    CodeTag?: ComponentType<{ children?: ReactNode }> | undefined;
    [spread: string]: unknown;
  };
}

declare module "react-syntax-highlighter/dist/esm/default-highlight" {
  import type { ComponentType } from "react";
  import type { SyntaxHighlighterProps } from "react-syntax-highlighter";

  const SyntaxHighlighter: ComponentType<SyntaxHighlighterProps>;
  export default SyntaxHighlighter;
}

declare module "react-syntax-highlighter/dist/esm/prism" {
  import type { ComponentType } from "react";
  import type { SyntaxHighlighterProps } from "react-syntax-highlighter";

  const SyntaxHighlighter: ComponentType<SyntaxHighlighterProps>;
  export default SyntaxHighlighter;
}

declare module "react-syntax-highlighter/dist/esm/styles/hljs/default-style" {
  import type { CSSProperties } from "react";

  const style: Record<string, CSSProperties>;
  export default style;
}

declare module "react-syntax-highlighter/dist/esm/styles/prism/prism" {
  import type { CSSProperties } from "react";

  const style: Record<string, CSSProperties>;
  export default style;
}

declare module "react-syntax-highlighter/dist/esm/create-element" {
  import type { CSSProperties } from "react";

  /** The style of a token with `classNames`, from the stylesheet, over `elementStyle`. */
  export function createStyleObject(
    classNames: unknown[],
    elementStyle: object,
    stylesheet: Record<string, CSSProperties>,
  ): { color?: string; [key: string]: unknown };
}
