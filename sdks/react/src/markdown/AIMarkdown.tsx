import {
  Children,
  Component,
  type ComponentProps,
  type ComponentType,
  createContext,
  isValidElement,
  lazy,
  memo,
  type ReactNode,
  Suspense,
  useContext,
  useMemo,
} from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";

import type { AIUIMediaURL } from "../generative-ui/AIUIMedia.js";
import { safeLinkUrl } from "../internal/urls.js";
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
  /**
   * Which images the Markdown loads, over the nearest `AIMarkdownImageUrlProvider`'s: the URL to
   * load for an image's https address, or `null` to show it as a link. None loads by default.
   */
  readonly imageUrl?: AIUIMediaURL | undefined;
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
  // The language is the agent's: one such as `constructor` must not find what every object has.
  const View = Object.hasOwn(codeBlocks, language) ? codeBlocks[language] : undefined;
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

// Whether what renders is inside a link, where an image can't become another one.
const InLinkContext = createContext(false);

// Links the agent wrote open beside the conversation, never in its place.
const Link = ({ children, href, title }: ComponentProps<"a">) => (
  <a href={href} rel="noopener noreferrer" target="_blank" title={title}>
    <InLinkContext.Provider value={true}>{children}</InLinkContext.Provider>
  </a>
);

const ImageUrlContext = createContext<AIUIMediaURL | undefined>(undefined);

export type AIMarkdownImageUrlProviderProps = {
  /**
   * The URL to load for an image's address, which is always https, or `null` to show the image
   * as a link. `aiUIPublicMediaURL` loads those on public hosts.
   */
  readonly imageUrl: AIUIMediaURL | undefined;
  readonly children?: ReactNode;
};

/**
 * Sets which images load in the agent's Markdown inside it: replies, thinking and the text of
 * the UI it writes. The counterpart of iOS's `aiMarkdownImageLoading`.
 *
 * ```tsx
 * <AIMarkdownImageUrlProvider imageUrl={(url) => (url.hostname === "images.example.com" ? url : null)}>
 *   <AgentSessionView state={state} />
 * </AIMarkdownImageUrlProvider>
 * ```
 */
export const AIMarkdownImageUrlProvider = ({ children, imageUrl }: AIMarkdownImageUrlProviderProps) => (
  <ImageUrlContext.Provider value={imageUrl}>{children}</ImageUrlContext.Provider>
);

// The address to load an image from: only one served over https, and only as `imageUrl` decides.
const imageSourceOf = (src: string | undefined, imageUrl: AIUIMediaURL | undefined) => {
  if (!src || !imageUrl) {
    return undefined;
  }
  let url: URL;
  try {
    url = new URL(src);
  } catch {
    return undefined;
  }
  if (url.protocol !== "https:" || !url.host) {
    return undefined;
  }
  const decided = imageUrl(url);
  return safeLinkUrl(decided === null || decided === undefined ? undefined : String(decided));
};

const hostOf = (src: string | undefined) => {
  try {
    return src ? new URL(src).host : undefined;
  } catch {
    return undefined;
  }
};

/**
 * An image the agent wrote: loaded only where the app allows it, since loading one sends a
 * request to whatever address the model wrote. Else a link to it, opened only when the person
 * follows it, and plain words inside another link or for an address that is not a web one.
 */
const Image = ({ alt, src, title }: ComponentProps<"img">) => {
  const strings = useAgentStrings();
  const imageUrl = useContext(ImageUrlContext);
  const inLink = useContext(InLinkContext);
  const address = typeof src === "string" ? src : undefined;
  const loaded = imageSourceOf(address, imageUrl);
  if (loaded) {
    return <img alt={alt ?? ""} loading="lazy" referrerPolicy="no-referrer" src={loaded} title={title} />;
  }
  const description = alt || hostOf(address) || "";
  const label = description ? strings.imageLink(description) : strings.image;
  const href = safeLinkUrl(address);
  if (!href || inLink) {
    return <span>{label}</span>;
  }
  return (
    <a href={href} rel="noopener noreferrer" target="_blank" title={title}>
      {label}
    </a>
  );
};

const COMPONENTS: Components = { a: Link, code: InlineCode, img: Image, pre: Pre };
const REMARK_PLUGINS = [remarkGfm];

// Parsed again only when the Markdown changes: a reply that is done doesn't parse on every update
// of the conversation around it.
const MarkdownBody = memo(({ children }: { children: string }) => (
  <ReactMarkdown components={COMPONENTS} remarkPlugins={REMARK_PLUGINS}>
    {children}
  </ReactMarkdown>
));
MarkdownBody.displayName = "MarkdownBody";

/**
 * Markdown as a reply shows it, GitHub's flavor: tables, task lists, strikethrough and links,
 * code blocks highlighted, and a Chart.js config in a `chartjs` or `json` block drawn as a chart.
 * The highlighter and Chart.js load only once a reply shows code or a chart. Links of a protocol
 * that is not a web or email one, such as `javascript:`, are dropped. Images load only where
 * `imageUrl` allows them, and show as links to their addresses otherwise. Its styles are those of
 * the `StreamingMessageView` around it.
 */
export const AIMarkdown = ({ children, codeBlocks, imageUrl }: AIMarkdownProps) => {
  const blocks = useMemo(() => (codeBlocks ? { ...DEFAULT_CODE_BLOCKS, ...codeBlocks } : DEFAULT_CODE_BLOCKS), [codeBlocks]);
  const inherited = useContext(ImageUrlContext);
  return (
    <CodeBlocksContext.Provider value={blocks}>
      <ImageUrlContext.Provider value={imageUrl ?? inherited}>
        <MarkdownBody>{children}</MarkdownBody>
      </ImageUrlContext.Provider>
    </CodeBlocksContext.Provider>
  );
};

