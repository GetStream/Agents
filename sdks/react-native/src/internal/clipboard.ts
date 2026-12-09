type ExpoClipboard = {
  setString?: (text: string) => void;
  setStringAsync?: (text: string) => Promise<boolean>;
};
type CommunityClipboard = { setString: (text: string) => void };

let community: CommunityClipboard | undefined;
let expo: ExpoClipboard | undefined;

try {
  community = require("@react-native-clipboard/clipboard").default;
} catch {
  // `@react-native-clipboard/clipboard` is not installed.
}
try {
  expo = require("expo-clipboard");
} catch {
  // `expo-clipboard` is not installed.
}

/**
 * Puts `text` on the clipboard, with `@react-native-clipboard/clipboard` or `expo-clipboard`,
 * whichever the app has; undefined when it has neither, and nothing offers to copy.
 */
export const setClipboardString: ((text: string) => void) | undefined = community
  ? (text) => community?.setString(text)
  : expo?.setStringAsync
    ? (text) => {
        expo?.setStringAsync?.(text).catch(() => undefined);
      }
    : expo?.setString
      ? (text) => expo?.setString?.(text)
      : undefined;
