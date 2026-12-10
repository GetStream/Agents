import {
  type ComponentType,
  createContext,
  Fragment,
  memo,
  type ReactNode,
  Suspense,
  useContext,
  useMemo,
} from "react";
import { Marked, type MarkedToken, type Token, type Tokens } from "marked";

import type { AIUIMediaURL } from "../generative-ui/AIUIMedia.js";
import { safeLinkUrl } from "../internal/urls.js";
import { useAgentStrings } from "../strings.js";
import { Fallback } from "./Fallback.js";

/** What a code block of a language with a view of its own is drawn from. */
export type AIMarkdownCodeBlockProps = {
  /** The block's text, such as a chart's JSON. */
  readonly data: string;
  /** The block as highlighted code, for a view that can't draw what it holds. */
  readonly fallback: ReactNode;
};

/** The views of code blocks by their language, such as `chartjs`, in place of code. */
export type AIMarkdownCodeBlocks = Readonly<Record<string, ComponentType<AIMarkdownCodeBlockProps>>>;

/** A component that highlights a fenced code block for a language, such as `AICodeHighlighter` from `/code`. */
export type AIMarkdownCodeHighlighter = ComponentType<{
  readonly code: string;
  readonly language: string;
}>;

export type AIMarkdownProps = {
  /** The Markdown. */
  readonly children: string;
  /**
   * Views for code blocks of the languages they name, over the nearest `AIMarkdownCodeProvider`'s.
   * For Chart.js charts, pass `chartCodeBlocks` from `@stream-io/stream-agents-react/charts`.
   */
  readonly codeBlocks?: AIMarkdownCodeBlocks | undefined;
  /**
   * Highlighter for fenced code blocks with a language, over the nearest `AIMarkdownCodeProvider`'s.
   * For syntax highlighting, pass `AICodeHighlighter` from `@stream-io/stream-agents-react/code`.
   */
  readonly codeHighlighter?: AIMarkdownCodeHighlighter | undefined;
  /**
   * Which images the Markdown loads, over the nearest `AIMarkdownImageUrlProvider`'s: the URL to
   * load for an image's https address, or `null` to show it as a link. None loads by default.
   */
  readonly imageUrl?: AIUIMediaURL | undefined;
};

const EMPTY_CODE_BLOCKS: AIMarkdownCodeBlocks = {};

const CodeBlocksContext = createContext<AIMarkdownCodeBlocks>(EMPTY_CODE_BLOCKS);
const CodeHighlighterContext = createContext<AIMarkdownCodeHighlighter | undefined>(undefined);

export type AIMarkdownCodeProviderProps = {
  /** Views for code blocks of the languages they name, such as `chartCodeBlocks` from `/charts`. */
  readonly codeBlocks?: AIMarkdownCodeBlocks | undefined;
  /** Syntax highlighter for fenced code blocks, such as `AICodeHighlighter` from `/code`. */
  readonly codeHighlighter?: AIMarkdownCodeHighlighter | undefined;
  readonly children?: ReactNode;
};

/**
 * Provides custom code-block views (such as charts from `/charts`) and/or a syntax highlighter
 * (from `/code`) to every `AIMarkdown` and `AgentSessionView` inside it.
 */
export const AIMarkdownCodeProvider = ({ children, codeBlocks, codeHighlighter }: AIMarkdownCodeProviderProps) => {
  const inheritedBlocks = useContext(CodeBlocksContext);
  const inheritedHighlighter = useContext(CodeHighlighterContext);
  const mergedBlocks = useMemo(
    () => (codeBlocks ? { ...inheritedBlocks, ...codeBlocks } : inheritedBlocks),
    [inheritedBlocks, codeBlocks],
  );
  return (
    <CodeBlocksContext.Provider value={mergedBlocks}>
      <CodeHighlighterContext.Provider value={codeHighlighter ?? inheritedHighlighter}>
        {children}
      </CodeHighlighterContext.Provider>
    </CodeBlocksContext.Provider>
  );
};

const languageOf = (lang: string | undefined) => lang?.trim().match(/^([\w-]+)/)?.[1];

/** Code shown plain, when no highlighter is provided, while it loads, when it can't, or in no language. */
const PlainCode = ({ code }: { code: string }) => (
  <pre className="str-agents__syntax-highlighter-pre">
    <code className="str-agents__syntax-highlighter-code">{code}</code>
  </pre>
);

/** A fenced code block: highlighted when a highlighter is provided, drawn when that language has a view. */
const CodeBlock = ({ code, language }: { code: string; language: string | undefined }) => {
  const codeBlocks = useContext(CodeBlocksContext);
  const Highlighter = useContext(CodeHighlighterContext);
  const plain = <PlainCode code={code} />;
  if (!language) {
    return plain;
  }
  const renderedCode = Highlighter ? (
    <Fallback fallback={plain} resetKey={code}>
      <Suspense fallback={plain}>
        <Highlighter code={code} language={language} />
      </Suspense>
    </Fallback>
  ) : (
    plain
  );
  // The language is the agent's: one such as `constructor` must not find what every object has.
  const View = Object.hasOwn(codeBlocks, language) ? codeBlocks[language] : undefined;
  return View ? <View data={code} fallback={renderedCode} /> : renderedCode;
};

// A code element outside a block is inline code: blocks are drawn whole by `CodeBlock`.
const InlineCode = ({ children }: { children: string }) => <code className="str-agents__code">{children}</code>;

// Whether what renders is inside a link, where an image can't become another one.
const InLinkContext = createContext(false);

const safeMarkdownLinkUrl = (url: string | undefined): string | undefined => {
  if (!url) {
    return undefined;
  }
  const web = safeLinkUrl(url);
  if (web) {
    return web;
  }
  try {
    return new URL(url, "https://relative.invalid/").protocol === "mailto:" ? url : undefined;
  } catch {
    return undefined;
  }
};

// Links the agent wrote open beside the conversation, never in its place.
const Link = ({ children, href, title }: { children: ReactNode; href: string | undefined; title: string | undefined }) => (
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
const Image = ({ alt, src, title }: { alt: string; src: string | undefined; title: string | undefined }) => {
  const strings = useAgentStrings();
  const imageUrl = useContext(ImageUrlContext);
  const inLink = useContext(InLinkContext);
  const loaded = imageSourceOf(src, imageUrl);
  if (loaded) {
    return <img alt={alt} loading="lazy" referrerPolicy="no-referrer" src={loaded} title={title} />;
  }
  const description = alt || hostOf(src) || "";
  const label = description ? strings.imageLink(description) : strings.image;
  const href = safeLinkUrl(src);
  if (!href || inLink) {
    return <span>{label}</span>;
  }
  return (
    <a href={href} rel="noopener noreferrer" target="_blank" title={title}>
      {label}
    </a>
  );
};

const markdown = new Marked({ gfm: true, breaks: false });

const HEADINGS = ["h1", "h2", "h3", "h4", "h5", "h6"] as const;

const NAMED_ENTITIES: Readonly<Record<string, string>> = {
  amp: "&",
  apos: "'",
  gt: ">",
  lt: "<",
  nbsp: "\u00a0",
  quot: '"',
};

const ENTITY = /&(?:(amp|apos|gt|lt|nbsp|quot)|#(\d+)|#x([\da-fA-F]+));/g;

const decodeEntities = (text: string): string => {
  if (!text.includes("&")) {
    return text;
  }
  return text.replace(ENTITY, (match, named: string | undefined, dec: string | undefined, hex: string | undefined) => {
    if (named) {
      return NAMED_ENTITIES[named] ?? match;
    }
    const code = dec ? Number.parseInt(dec, 10) : hex ? Number.parseInt(hex, 16) : -1;
    if (code <= 0 || code > 0x10ffff || (code >= 0xd800 && code <= 0xdfff)) {
      return "\ufffd";
    }
    return String.fromCodePoint(code);
  });
};

const renderTokens = (tokens: readonly Token[] | undefined): ReactNode[] =>
  tokens ? tokens.map((token, index) => renderToken(token as MarkedToken, index)) : [];

const renderParagraphTokens = (tokens: readonly Token[]): ReactNode[] => {
  const nodes = renderTokens(tokens);
  const lastIndex = nodes.length - 1;
  const last = nodes[lastIndex];
  if (typeof last === "string") {
    const trimmed = last.replace(/[ \t]+$/, "");
    nodes[lastIndex] = trimmed || null;
  }
  return nodes;
};

const renderToken = (token: MarkedToken, key: number): ReactNode => {
  switch (token.type) {
    case "space":
    case "def":
      return null;
    case "heading": {
      const depth = Math.min(Math.max(token.depth, 1), 6);
      const Tag = HEADINGS[depth - 1] ?? "h6";
      return <Tag key={key}>{renderTokens(token.tokens)}</Tag>;
    }
    case "paragraph":
      return <p key={key}>{renderParagraphTokens(token.tokens)}</p>;
    case "text":
      return token.tokens ? <Fragment key={key}>{renderTokens(token.tokens)}</Fragment> : decodeEntities(token.text);
    case "escape":
      return decodeEntities(token.text);
    case "strong":
      return <strong key={key}>{renderTokens(token.tokens)}</strong>;
    case "em":
      return <em key={key}>{renderTokens(token.tokens)}</em>;
    case "del":
      return <del key={key}>{renderTokens(token.tokens)}</del>;
    case "codespan":
      return <InlineCode key={key}>{token.text}</InlineCode>;
    case "code":
      return <CodeBlock code={token.text} key={key} language={languageOf(token.lang)} />;
    case "br":
      return <br key={key} />;
    case "hr":
      return <hr key={key} />;
    case "blockquote":
      return <blockquote key={key}>{renderTokens(token.tokens)}</blockquote>;
    case "checkbox":
      return (
        <Fragment key={key}>
          <input checked={token.checked} disabled readOnly type="checkbox" />{" "}
        </Fragment>
      );
    case "list": {
      const items = token.items.map((item: Tokens.ListItem, i) => (
        <li className={item.task ? "task-list-item" : undefined} key={i}>
          {renderTokens(item.tokens)}
        </li>
      ));
      if (token.ordered) {
        const start = typeof token.start === "number" && token.start !== 1 ? token.start : undefined;
        return (
          <ol key={key} start={start}>
            {items}
          </ol>
        );
      }
      return <ul key={key}>{items}</ul>;
    }
    case "table":
      return (
        <table key={key}>
          <thead>
            <tr>
              {token.header.map((cell: Tokens.TableCell, i) => (
                <th key={i} style={cell.align ? { textAlign: cell.align } : undefined}>
                  {renderTokens(cell.tokens)}
                </th>
              ))}
            </tr>
          </thead>
          {token.rows.length > 0 && (
            <tbody>
              {token.rows.map((row: Tokens.TableCell[], rowIndex) => (
                <tr key={rowIndex}>
                  {row.map((cell: Tokens.TableCell, cellIndex) => (
                    <td key={cellIndex} style={cell.align ? { textAlign: cell.align } : undefined}>
                      {renderTokens(cell.tokens)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          )}
        </table>
      );
    case "link":
      return (
        <Link
          href={safeMarkdownLinkUrl(token.href)}
          key={key}
          title={token.title ? decodeEntities(token.title) : undefined}
        >
          {token.autolink ? token.text : renderTokens(token.tokens)}
        </Link>
      );
    case "image":
      return (
        <Image
          alt={decodeEntities(token.text)}
          key={key}
          src={token.href}
          title={token.title ? decodeEntities(token.title) : undefined}
        />
      );
    case "html":
      return token.raw;
    case "list_item":
      return <li key={key}>{renderTokens(token.tokens)}</li>;
  }
};

// Parsed again only when the Markdown changes: a reply that is done doesn't parse on every update
// of the conversation around it.
const MarkdownBody = memo(({ children }: { children: string }) => <>{renderTokens(markdown.lexer(children))}</>);
MarkdownBody.displayName = "MarkdownBody";

/**
 * Markdown as a reply shows it, GitHub's flavor: tables, task lists, strikethrough and links.
 * Syntax highlighting (`@stream-io/stream-agents-react/code`) and Chart.js charts
 * (`@stream-io/stream-agents-react/charts`) are opt-in via `AIMarkdownCodeProvider` or the
 * `codeHighlighter` and `codeBlocks` props, keeping their peers optional. Links of a protocol
 * that is not a web or email one, such as `javascript:`, are dropped. Images load only where
 * `imageUrl` allows them, and show as links to their addresses otherwise. Its styles are those of
 * the `StreamingMessageView` around it.
 */
export const AIMarkdown = ({ children, codeBlocks, codeHighlighter, imageUrl }: AIMarkdownProps) => {
  const inheritedBlocks = useContext(CodeBlocksContext);
  const inheritedHighlighter = useContext(CodeHighlighterContext);
  const inheritedImageUrl = useContext(ImageUrlContext);
  const blocks = useMemo(
    () => (codeBlocks ? { ...inheritedBlocks, ...codeBlocks } : inheritedBlocks),
    [inheritedBlocks, codeBlocks],
  );
  return (
    <CodeBlocksContext.Provider value={blocks}>
      <CodeHighlighterContext.Provider value={codeHighlighter ?? inheritedHighlighter}>
        <ImageUrlContext.Provider value={imageUrl ?? inheritedImageUrl}>
          <MarkdownBody>{children}</MarkdownBody>
        </ImageUrlContext.Provider>
      </CodeHighlighterContext.Provider>
    </CodeBlocksContext.Provider>
  );
};
