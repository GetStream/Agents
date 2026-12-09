// URLs the agent or another person wrote, checked before a view puts them in an `href` or a
// `src`: React 18 would let `javascript:` through.

// Only a URL's protocol is read: a relative URL is resolved against this.
const BASE = "https://relative.invalid/";

const MEDIA = /^data:(image|audio|video)\//i;

const protocolOf = (url: string): string | undefined => {
  try {
    return new URL(url, BASE).protocol;
  } catch {
    return undefined;
  }
};

/** `url` when it is a web link, absolute or relative; undefined for anything else, such as `javascript:`. */
export const safeLinkUrl = (url: string | undefined): string | undefined => {
  if (!url) {
    return undefined;
  }
  const protocol = protocolOf(url);
  return protocol === "http:" || protocol === "https:" ? url : undefined;
};

/**
 * `url` when an attachment may be opened from it: a web URL, absolute or relative, an object URL
 * of something the device holds, or a picture, sound or video as a data URL. Undefined for
 * anything else, such as `javascript:` or `data:text/html`.
 */
export const safeAttachmentUrl = (url: string | undefined): string | undefined => {
  if (!url) {
    return undefined;
  }
  switch (protocolOf(url)) {
    case "http:":
    case "https:":
    case "blob:":
      return url;
    case "data:":
      return MEDIA.test(url) ? url : undefined;
    default:
      return undefined;
  }
};
