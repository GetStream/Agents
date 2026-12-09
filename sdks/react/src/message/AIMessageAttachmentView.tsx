import type { MessageAttachment, MessageRole } from "@stream-io/stream-agents/chat";

import { IconFile } from "../icons.js";
import { safeAttachmentUrl } from "../internal/urls.js";
import { cx } from "../internal/utils.js";
import { useAgentStrings } from "../strings.js";

export { safeAttachmentUrl } from "../internal/urls.js";

const extensionOf = (attachment: MessageAttachment) => {
  for (const candidate of [attachment.name, attachment.url]) {
    if (!candidate || candidate.startsWith("data:")) {
      continue;
    }
    const file = candidate.split(/[?#]/)[0]?.split("/").pop() ?? "";
    const dot = file.lastIndexOf(".");
    if (dot > 0 && dot < file.length - 1) {
      return file.slice(dot + 1);
    }
  }
  return attachment.mimeType?.split("/")[1]?.split(/[+;]/)[0];
};

const fileSize = (bytes: number) => {
  const units = ["B", "KB", "MB", "GB"];
  let size = bytes;
  let unit = 0;
  while (size >= 1000 && unit < units.length - 1) {
    size /= 1000;
    unit += 1;
  }
  return `${unit === 0 ? size : size.toFixed(2)} ${units[unit]}`;
};

/** An attachment's type and size, such as "PDF · 2.34 MB". */
export const attachmentDetails = (attachment: MessageAttachment): string =>
  [extensionOf(attachment)?.toUpperCase(), attachment.size === undefined ? undefined : fileSize(attachment.size)]
    .filter(Boolean)
    .join(" · ");

export type AIMessageAttachmentViewProps = {
  readonly attachment: MessageAttachment;
  /** Who sent it, which sets the side it leans to. */
  readonly role?: MessageRole | undefined;
  readonly className?: string | undefined;
};

/**
 * An attachment on a message: a picture as a thumbnail that opens it, a sound or a video with its
 * player, and a file with its name, type and size.
 */
export const AIMessageAttachmentView = ({ attachment, className, role = "assistant" }: AIMessageAttachmentViewProps) => {
  const strings = useAgentStrings();
  const url = safeAttachmentUrl(attachment.url);
  const name =
    attachment.name ||
    (url && !url.startsWith("data:") ? url.split(/[?#]/)[0]?.split("/").pop() : undefined) ||
    (attachment.kind === "image" ? strings.image : strings.file);
  const classes = cx(
    "str-agents__message-attachment",
    `str-agents__message-attachment--${attachment.kind}`,
    `str-agents__message-attachment--${role}`,
    className,
  );
  if (url && attachment.kind === "image") {
    return (
      <a className={classes} href={url} rel="noopener noreferrer" target="_blank">
        <img alt={name} className="str-agents__message-attachment__image" src={url} />
      </a>
    );
  }
  if (url && attachment.kind === "audio") {
    return <audio aria-label={name} className={classes} controls src={url} />;
  }
  if (url && attachment.kind === "video") {
    return <video aria-label={name} className={classes} controls src={url} />;
  }
  const details = attachmentDetails(attachment);
  const content = (
    <>
      <span className="str-agents__message-attachment__file-icon">
        <IconFile />
      </span>
      <span className="str-agents__message-attachment__file-text">
        <span className="str-agents__message-attachment__file-name">{name}</span>
        {details && <span className="str-agents__message-attachment__file-details">{details}</span>}
      </span>
    </>
  );
  return url ? (
    <a className={classes} download={attachment.name} href={url} rel="noopener noreferrer" target="_blank">
      {content}
    </a>
  ) : (
    <div className={classes}>{content}</div>
  );
};
