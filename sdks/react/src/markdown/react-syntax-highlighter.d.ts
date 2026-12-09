// react-syntax-highlighter ships no types, and @types/react-syntax-highlighter is not worth a
// dependency for the one component this package reads, from inside CodeHighlighter only.
declare module "react-syntax-highlighter/dist/esm/prism-async-light.js" {
  import type { ComponentType, ElementType } from "react";

  const PrismAsyncLight: ComponentType<{
    children: string;
    language?: string | undefined;
    useInlineStyles?: boolean;
    showLineNumbers?: boolean;
    PreTag?: ElementType;
    CodeTag?: ElementType;
  }>;
  export default PrismAsyncLight;
}
