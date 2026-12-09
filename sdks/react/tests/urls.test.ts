import { describe, expect, it } from "vitest";

import { safeAttachmentUrl, safeLinkUrl } from "../src/internal/urls.js";

const scripts = [
  "javascript:alert(1)",
  "JaVaScRiPt:alert(1)",
  "  javascript:alert(1)",
  "\njavascript:alert(1)",
  "java\tscript:alert(1)",
  "java\nscript:alert(1)",
  "vbscript:msgbox(1)",
];

describe("safeLinkUrl", () => {
  it("refuses a script, however its scheme is cased, padded or split", () => {
    expect(scripts.map(safeLinkUrl)).toEqual(scripts.map(() => undefined));
  });

  it("keeps a web link, absolute or relative, as written", () => {
    const links = ["https://stream.io/docs", "HTTP://example.com", "/help/billing", "faq#refunds", "//cdn.example.com/a"];
    expect(links.map(safeLinkUrl)).toEqual(links);
  });

  it("refuses every other scheme: data, blob, file, mail", () => {
    const others = [
      "data:text/html,<script>alert(1)</script>",
      "data:image/png;base64,iVBORw0KGgo=",
      "blob:https://example.com/0b1c",
      "file:///etc/passwd",
      "mailto:a@example.com",
    ];
    expect(others.map(safeLinkUrl)).toEqual(others.map(() => undefined));
  });

  it("gives nothing for nothing", () => {
    expect([safeLinkUrl(undefined), safeLinkUrl("")]).toEqual([undefined, undefined]);
  });
});

describe("safeAttachmentUrl", () => {
  it("refuses a script, however its scheme is cased, padded or split", () => {
    expect(scripts.map(safeAttachmentUrl)).toEqual(scripts.map(() => undefined));
  });

  it("keeps a web URL, absolute or relative, and an object URL of the device", () => {
    const urls = ["https://cdn.example.com/a.pdf", "/uploads/receipt.png", "blob:https://example.com/0b1c"];
    expect(urls.map(safeAttachmentUrl)).toEqual(urls);
  });

  it("keeps a picture, sound or video as a data URL, and refuses a page or text as one", () => {
    const media = ["data:image/png;base64,iVBORw0KGgo=", "DATA:IMAGE/JPEG;base64,/9j/", "data:audio/mpeg;base64,SUQz", "data:video/mp4;base64,AAAA"];
    const pages = ["data:text/html,<script>alert(1)</script>", "data:text/plain,hi", "data:,hi", "data:application/pdf;base64,JVBE"];
    expect(media.map(safeAttachmentUrl)).toEqual(media);
    expect(pages.map(safeAttachmentUrl)).toEqual(pages.map(() => undefined));
  });

  it("reads the media type at the start of a data URL, not one named later inside it", () => {
    expect(safeAttachmentUrl("data:text/html,<img src='data:image/png;base64,AA'><script>alert(1)</script>")).toBeUndefined();
  });
});
