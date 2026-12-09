import type { SourcePart } from "@stream-io/stream-agents/chat";

import { safeLinkUrl } from "../internal/urls.js";
import { cx } from "../internal/utils.js";
import { useAgentStrings } from "../strings.js";

const hostOf = (url: string) => {
  try {
    return new URL(url).hostname.replace(/^www\./, "");
  } catch {
    return url;
  }
};

export type SourcesRowProps = {
  readonly sources: readonly SourcePart[];
  readonly className?: string | undefined;
};

/** The pages a reply cites, each a link with its title and site. Only web links open. */
export const SourcesRow = ({ className, sources }: SourcesRowProps) => {
  const strings = useAgentStrings();
  if (!sources.length) {
    return null;
  }
  return (
    <ul aria-label={strings.sources} className={cx("str-agents__sources", className)}>
      {sources.map((source) => {
        const href = safeLinkUrl(source.url);
        const content = (
          <>
            <span className="str-agents__sources__title">{source.title || hostOf(source.url)}</span>
            <span className="str-agents__sources__host">{hostOf(source.url)}</span>
          </>
        );
        return (
          <li className="str-agents__sources__item" key={source.id}>
            {/* A page that is not a web page, such as `javascript:`, shows without a link. */}
            {href ? (
              <a className="str-agents__sources__link" href={href} rel="noopener noreferrer" target="_blank" title={source.citation}>
                {content}
              </a>
            ) : (
              <span className="str-agents__sources__link" title={source.citation}>
                {content}
              </span>
            )}
          </li>
        );
      })}
    </ul>
  );
};
