import type { MessageAttachment, MessageRole } from "@stream-io/stream-agents/chat";
import { Image, Linking, Pressable, StyleSheet, Text, View } from "react-native";

import { type AIIcons, useAIIcons } from "../icons";
import { primitives } from "../internal/tokens";
import { useAgentStrings } from "../strings";
import { useAgentTheme } from "../theme";

/** The extension of its name, else of its URL. */
const pathExtensionOf = (attachment: MessageAttachment) => {
  for (const candidate of [attachment.name, attachment.url]) {
    if (!candidate || candidate.startsWith("data:")) continue;
    const path = candidate.split(/[?#]/)[0] ?? "";
    const file = path.split("/").pop() ?? "";
    const dot = file.lastIndexOf(".");
    if (dot > 0 && dot < file.length - 1) return file.slice(dot + 1);
  }
  return undefined;
};

const extensionOf = (attachment: MessageAttachment) =>
  pathExtensionOf(attachment) ?? attachment.mimeType?.split("/")[1]?.split(/[+;]/)[0];

const ARCHIVE_EXTENSIONS = ["7z", "bz2", "gz", "rar", "tar", "tgz", "xz", "zip"];
const ARCHIVE_SUBTYPES = ["gzip", "vnd.rar", "x-7z-compressed", "x-bzip2", "x-rar-compressed", "x-tar", "zip"];
const AUDIO_EXTENSIONS = ["aac", "flac", "m4a", "mp3", "ogg", "opus", "wav"];
const IMAGE_EXTENSIONS = ["bmp", "gif", "heic", "heif", "jpeg", "jpg", "png", "svg", "webp"];
const VIDEO_EXTENSIONS = ["avi", "m4v", "mkv", "mov", "mp4", "webm"];

const KIND_ICONS: Partial<Record<MessageAttachment["kind"], "Audio" | "Image" | "Video">> = {
  audio: "Audio",
  image: "Image",
  video: "Video",
};

/**
 * The icon of a file's type, from its media type, else from the extension of its name or URL,
 * else from its kind.
 */
const fileTypeIcon = (
  attachment: MessageAttachment,
): keyof Pick<AIIcons, "Archive" | "Audio" | "File" | "Image" | "Pdf" | "Video"> => {
  const [type, subtype] = attachment.mimeType?.toLowerCase().split(";")[0]?.trim().split("/") ?? [];
  const extension = pathExtensionOf(attachment)?.toLowerCase();
  const is = (wanted: string, extensions: string[]) =>
    type ? type === wanted : !!extension && extensions.includes(extension);
  if (type ? subtype === "pdf" : extension === "pdf") return "Pdf";
  if (is("image", IMAGE_EXTENSIONS)) return "Image";
  if (is("audio", AUDIO_EXTENSIONS)) return "Audio";
  if (is("video", VIDEO_EXTENSIONS)) return "Video";
  if (type ? !!subtype && ARCHIVE_SUBTYPES.includes(subtype) : !!extension && ARCHIVE_EXTENSIONS.includes(extension)) {
    return "Archive";
  }
  return (!type && !extension && KIND_ICONS[attachment.kind]) || "File";
};

const FILE_SIZE_UNITS = ["B", "kB", "MB", "GB"];

/** A size in bytes to three significant digits, such as "2.34 MB", as the chat SDK writes it. */
export const formatFileSize = (bytes: number) => {
  const exponent =
    bytes <= 0 ? 0 : Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), FILE_SIZE_UNITS.length - 1);
  const mantissa = bytes / 1024 ** exponent;
  // `toPrecision` turns exponential past three integer digits (1000–1023 of a unit).
  const formatted = mantissa >= 1000 ? Math.round(mantissa).toString() : mantissa.toPrecision(3);
  return `${formatted} ${FILE_SIZE_UNITS[exponent]}`;
};

/** An attachment's type and size, such as "PDF · 2.34 MB". */
export const attachmentDetails = (attachment: MessageAttachment): string =>
  [extensionOf(attachment)?.toUpperCase(), attachment.size !== undefined ? formatFileSize(attachment.size) : undefined]
    .filter(Boolean)
    .join(" · ");

// Only a web URL opens; anything else, such as a local file, a data URL or `javascript:`, doesn't.
const isWebUrl = (url: string | undefined): url is string => !!url && /^https?:\/\//i.test(url);

const open = (url: string) => {
  Linking.openURL(url).catch(() => undefined);
};

export type AIMessageAttachmentViewProps = {
  readonly attachment: MessageAttachment;
  /** Who sent it, which sets the side it leans to. */
  readonly role?: MessageRole | undefined;
};

/**
 * An attachment on a message: an image as a thumbnail, any other file, a sound or a video
 * included, with its type's icon, name, type and size. A file at a web URL opens in the browser
 * when tapped; an image doesn't open.
 */
export const AIMessageAttachmentView = ({ attachment, role = "assistant" }: AIMessageAttachmentViewProps) => {
  const strings = useAgentStrings();
  const { colors, message } = useAgentTheme();
  const styles = message?.attachment;
  const icons = useAIIcons();
  const { url } = attachment;
  const name =
    attachment.name ||
    (url && !url.startsWith("data:") ? url.split(/[?#]/)[0]?.split("/").pop() : undefined) ||
    (attachment.kind === "image" ? strings.image : strings.file);

  if (attachment.kind === "image" && url) {
    return (
      <View
        accessibilityLabel={name}
        accessibilityRole="image"
        accessible
        style={[
          defaultStyles.image,
          { backgroundColor: message?.attachmentImagePlaceholder ?? colors.grey_whisper },
          styles?.image,
        ]}
        testID={`ai-message-attachment-${role}`}
      >
        <Image accessibilityIgnoresInvertColors resizeMode="cover" source={{ uri: url }} style={StyleSheet.absoluteFill} />
      </View>
    );
  }

  const details = attachmentDetails(attachment);
  const TypeIcon = icons[fileTypeIcon(attachment)];
  const content = (
    <>
      <View
        style={[
          defaultStyles.fileIcon,
          { backgroundColor: message?.attachmentIconBackground ?? colors.accent_blue },
          styles?.fileIcon,
        ]}
      >
        <TypeIcon color={message?.attachmentIcon ?? colors.white} size={20} />
      </View>
      <View style={defaultStyles.fileText}>
        <Text
          ellipsizeMode="middle"
          numberOfLines={1}
          style={[defaultStyles.fileName, { color: message?.attachmentName ?? colors.black }, styles?.fileName]}
        >
          {name}
        </Text>
        {details ? (
          <Text
            numberOfLines={1}
            style={[defaultStyles.fileDetails, { color: message?.attachmentDetails ?? colors.grey }, styles?.fileDetails]}
          >
            {details}
          </Text>
        ) : null}
      </View>
    </>
  );
  const fileStyle = [
    defaultStyles.file,
    {
      backgroundColor: message?.attachmentBackground ?? colors.white,
      borderColor: message?.attachmentBorder ?? colors.grey_gainsboro,
    },
    styles?.file,
  ];

  return isWebUrl(url) ? (
    <Pressable
      accessibilityRole="link"
      onPress={() => open(url)}
      style={({ pressed }) => [fileStyle, { opacity: pressed ? 0.7 : 1 }]}
      testID={`ai-message-attachment-${role}`}
    >
      {content}
    </Pressable>
  ) : (
    <View accessible style={fileStyle} testID={`ai-message-attachment-${role}`}>
      {content}
    </View>
  );
};

const defaultStyles = StyleSheet.create({
  // A 36 tile with a 20 icon, 8 padding, 10 apart, at most 280 wide.
  file: {
    alignItems: "center",
    borderRadius: 16,
    borderWidth: 1,
    flexDirection: "row",
    gap: 10,
    maxWidth: 280,
    padding: 8,
  },
  fileDetails: { fontSize: primitives.typographyFontSizeXs },
  fileIcon: {
    alignItems: "center",
    borderRadius: 8,
    height: 36,
    justifyContent: "center",
    width: 36,
  },
  fileName: { fontSize: primitives.typographyFontSizeSm, fontWeight: "600" },
  fileText: { flexShrink: 1 },
  image: { borderRadius: 16, height: 180, overflow: "hidden", width: 180 },
});
