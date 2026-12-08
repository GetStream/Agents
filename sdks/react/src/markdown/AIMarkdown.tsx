import {
  Children,
  Component,
  type ComponentProps,
  type ComponentType,
  createContext,
  isValidElement,
  lazy,
  type ReactNode,
  Suspense,
  useContext,
  useMemo,
} from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";

import { cx } from "../internal/utils.js";
import { useAgentStrings } from "../strings.js";
import { parseChartConfig } from "./chartConfig.js";

const CodeHighlighter = lazy(() => import("./CodeHighlighter.js"));
const ChartCanvas = lazy(() => import("./Chart.js"));

/** What a code block of a language with a view of its own is drawn from. */
export type AIMarkdownCodeBlockProps = {
  /** The block's text, such as a chart's JSON. */
  readonly data: string;
  /** The block as highlighted code, for a view that can't draw what it holds. */
  readonly fallback: ReactNode;
};

/** The views of code blocks by their language, such as `chartjs`, in place of highlighted code. */
export type AIMarkdownCodeBlocks = Readonly<Record<string, ComponentType<AIMarkdownCodeBlockProps>>>;

export type AIMarkdownProps = {
  /** The Markdown. */
  readonly children: string;
  /**
   * Views for code blocks of the languages they name, over the defaults: `chartjs` and `json`
   * draw a Chart.js config as a chart.
   */
  readonly codeBlocks?: AIMarkdownCodeBlocks | undefined;
};

/** Shows what a view's children throw, such as a chunk that failed to load, as `fallback`. */
class Fallback extends Component<{ children: ReactNode; fallback: ReactNode; resetKey: string }, { failed: boolean }> {
  override state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  override componentDidUpdate(previous: { resetKey: string }) {
    if (this.state.failed && previous.resetKey !== this.props.resetKey) {
      this.setState({ failed: false });
    }
  }

  override render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}

/** A Chart.js config drawn as a chart, else the block as code. */
export const AIChart = ({ data, fallback }: AIMarkdownCodeBlockProps) => {
  const strings = useAgentStrings();
  const config = useMemo(() => parseChartConfig(data), [data]);
  if (!config) {
    return <>{fallback}</>;
  }
  return (
    <Fallback fallback={fallback} resetKey={data}>
      <Suspense fallback={<div className="str-agents__chart--loading">{strings.chartLoading}</div>}>
        <ChartCanvas config={config} />
      </Suspense>
    </Fallback>
  );
};

const DEFAULT_CODE_BLOCKS: AIMarkdownCodeBlocks = { chartjs: AIChart, json: AIChart };

const CodeBlocksContext = createContext<AIMarkdownCodeBlocks>(DEFAULT_CODE_BLOCKS);

const languageOf = (className: string | undefined) => className?.match(/language-([\w-]+)/)?.[1];

/** Code shown plain, while its highlighter loads, when it can't, or in no language. */
const PlainCode = ({ code }: { code: string }) => (
  <pre className="str-agents__syntax-highlighter-pre">
    <code className="str-agents__syntax-highlighter-code">{code}</code>
  </pre>
);

/** A fenced code block: highlighted when it names a language, drawn when that language has a view. */
const CodeBlock = ({ code, language }: { code: string; language: string | undefined }) => {
  const codeBlocks = useContext(CodeBlocksContext);
  const plain = <PlainCode code={code} />;
  if (!language) {
    return plain;
  }
  const highlighted = (
    <Fallback fallback={plain} resetKey={code}>
      <Suspense fallback={plain}>
        <CodeHighlighter code={code} language={language} />
      </Suspense>
    </Fallback>
  );
  const View = codeBlocks[language];
  return View ? <View data={code} fallback={highlighted} /> : highlighted;
};

const Pre = ({ children }: ComponentProps<"pre">) => {
  const [code] = Children.toArray(children);
  if (isValidElement<{ className?: string; children?: ReactNode }>(code)) {
    const text = String(code.props.children ?? "").replace(/\n$/, "");
    return <CodeBlock code={text} language={languageOf(code.props.className)} />;
  }
  return <pre>{children}</pre>;
};

// A code element outside a block is inline code: blocks are drawn whole by `Pre`.
const InlineCode = ({ children, className }: ComponentProps<"code">) => (
  <code className={cx("str-agents__code", className)}>{children}</code>
);

// Links the agent wrote open beside the conversation, never in its place.
const Link = ({ children, href, title }: ComponentProps<"a">) => (
  <a href={href} rel="noopener noreferrer" target="_blank" title={title}>
    {children}
  </a>
);

const COMPONENTS: Components = { a: Link, code: InlineCode, pre: Pre };
const REMARK_PLUGINS = [remarkGfm];

/**
 * Markdown as a reply shows it, GitHub's flavor: tables, task lists, strikethrough and links,
 * code blocks highlighted, and a Chart.js config in a `chartjs` or `json` block drawn as a chart.
 * The highlighter and Chart.js load only once a reply shows code or a chart. Links of a protocol
 * that is not a web or email one, such as `javascript:`, are dropped. Its styles are those of the
 * `StreamingMessageView` around it.
 */
export const AIMarkdown = ({ children, codeBlocks }: AIMarkdownProps) => {
  const blocks = useMemo(() => (codeBlocks ? { ...DEFAULT_CODE_BLOCKS, ...codeBlocks } : DEFAULT_CODE_BLOCKS), [codeBlocks]);
  return (
    <CodeBlocksContext.Provider value={blocks}>
      <ReactMarkdown components={COMPONENTS} remarkPlugins={REMARK_PLUGINS}>
        {children}
      </ReactMarkdown>
    </CodeBlocksContext.Provider>
  );
};
