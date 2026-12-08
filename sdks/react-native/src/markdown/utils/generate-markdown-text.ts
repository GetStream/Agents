import { find } from "linkifyjs";

import type { LinkInfo } from "../types";

/** `text`, cut to `length` characters with `...` at the end when it is longer. */
const truncate = (text: string, length: number) => {
  const characters = Array.from(text);
  return characters.length <= length ? text : `${characters.slice(0, length - 3).join("")}...`;
};

export function escapeRegExp(text: string) {
  return text.replace(/[-[\]{}()*+?.,/\\^$|#]/g, "\\$&");
}

/**
 * A markdown link or image, such as `[Google](https://www.google.com "Search")`: a label that may
 * hold one level of brackets, then a URL in angle brackets or one that may hold one level of
 * parentheses, then an optional title. No part crosses a line, and every repeated part starts
 * with a character the others can't, so the match is linear in a line: a greedy `.*` on both
 * label and URL took seconds on a few kilobytes of `[](`.
 */
const MARKDOWN_LINK_RE =
  /\[(?:[^[\]\n]|\[[^[\]\n]*\])*\]\((?:<[^<>\n]*>|(?:[^()\s]|\([^()\s]*\))*)(?:\s+(?:"[^"\n]*"|'[^'\n]*'|\([^()\n]*\)))?\s*\)/g;

/** Removes markdown links such as `[Google](https://www.google.com)` from `input`. */
const removeMarkdownLinksFromText = (input: string) => input.replace(MARKDOWN_LINK_RE, "");

/** Removes `@name@domain.tld` mentions so a username with an email is not parsed as a link. */
const removeUserNamesWithEmailFromText = (input: string) =>
  input.replace(/@(\w+(\.\w+)?)(@\w+\.\w+)/g, "");

export const parseLinksFromText = (input?: string): LinkInfo[] => {
  if (!input) {
    return [];
  }
  const strippedInput = [removeMarkdownLinksFromText, removeUserNamesWithEmailFromText].reduce(
    (acc, fn) => fn(acc),
    input,
  );

  const links = find(strippedInput, "url");
  const emails = find(strippedInput, "email");

  const result: LinkInfo[] = [...links, ...emails].map(({ href, value }) => {
    let hrefWithProtocol = href;
    // Hrefs without a built-in scheme get `http://`:
    // https://reactnative.dev/docs/0.73/linking?syntax=ios#built-in-url-schemes
    const pattern = new RegExp(/^(mailto:|tel:|sms:|\S+:\/\/)/);
    if (!pattern.test(hrefWithProtocol)) {
      hrefWithProtocol = "http://" + hrefWithProtocol;
    }

    return {
      raw: value,
      url: hrefWithProtocol,
    };
  });

  return result;
};

export const generateMarkdownText = (text?: string) => {
  if (!text) {
    return null;
  }

  let resultText = text;

  const linkInfos = parseLinksFromText(resultText);
  if (linkInfos.length > 0) {
    // Every link wrapped in markdown link syntax in one pass over the text, so a link is wrapped
    // once however often it repeats, a link that starts another is not wrapped inside it (the
    // longest is tried first), and a `$` in a URL stays a `$`. Replacing each link in turn over
    // the whole text wrapped the links already wrapped again, doubling the text for every
    // repeat, until a reply listing one URL 20 times threw while it rendered.
    const urlOf = new Map<string, string>();
    for (const { raw, url } of linkInfos) {
      if (!urlOf.has(raw)) urlOf.set(raw, url);
    }
    const raws = [...urlOf.keys()].sort((a, b) => b.length - a.length);
    const linkRegEx = new RegExp(raws.map(escapeRegExp).join("|"), "g");
    resultText = resultText.replace(linkRegEx, (raw: string, offset: number, full: string) =>
      // A link right after `@` stays plain text, so a mention such as `@test.user@gmail.com`
      // isn't a link.
      full[offset - 1] === "@" ? raw : `[${truncate(raw, 200)}](${urlOf.get(raw) ?? raw})`,
    );
  }

  // Collapses indentation after a newline, except in code and before a list item (a `-`, `*`, `+`
  // or `1.` marker followed by a space, at any nesting depth, optionally quoted with `>`).
  const LIST_START_RE = /^[ \t]*(?:> ?)*?(?:[*+-]|\d+\.)(?: |\t)(?:\[(?: |x|X)\] )?/;

  resultText = resultText.replace(
    // 1) fenced code blocks (``` <some code here> ```)
    // 2) inline code (`…`)
    // 3) newline followed by 2 or more spaces/tabs
    /(```[\s\S]*?```|`[^`]*?`)|\n([ \t]{2,})/g,
    (match, code, spaces, offset, full) => {
      // Code spans and fences are returned untouched.
      if (code) return code;

      const after = full.slice(offset + match.length);

      return LIST_START_RE.test(after) ? `\n${spaces}` : "\n";
    },
  );

  // A blank line before each fence makes the parser treat it as a separate block, which code blocks
  // inside list items need. The renderer cleans up the closing state of the code block.
  resultText = resultText.replace(/\n```/g, "\n\n```\n");

  const codeBlockCounts = (resultText.match(/```/g) || []).length;
  if (codeBlockCounts % 2 > 0) {
    resultText += "```";
  }

  return resultText;
};
