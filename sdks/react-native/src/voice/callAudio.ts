import { PermissionsAndroid, Platform } from "react-native";

type CallManager = {
  start: (config?: { audioRole?: "communicator" | "listener"; deviceEndpointType?: "speaker" | "earpiece" }) => void;
  stop: () => void;
};

let callManager: CallManager | undefined;

try {
  // Stream's React Native video SDK, which routes a call's audio, and which only a call needs.
  callManager = require("@stream-io/video-react-native-sdk").callManager;
} catch {
  // `@stream-io/video-react-native-sdk` is not installed.
}

/**
 * Plays the call on the speaker rather than the earpiece, as iOS's and Android's `VoiceSession`
 * do: an agent you talk to hands-free wants the speaker. It takes effect as the call is joined, so
 * it is called before.
 */
export const startCallAudio = () => callManager?.start({ audioRole: "communicator", deviceEndpointType: "speaker" });

/** Hands the audio back to the app once the call is over. */
export const stopCallAudio = () => callManager?.stop();

/**
 * Asks for the microphone, as iOS's and Android's `VoiceView` do before a call. Android asks here;
 * iOS asks as the call turns the microphone on. Resolves whether the call can hear the person.
 */
export const requestMicrophone = async (): Promise<boolean> => {
  if (Platform.OS !== "android") {
    return true;
  }
  const permission = PermissionsAndroid.PERMISSIONS.RECORD_AUDIO;
  if (await PermissionsAndroid.check(permission)) {
    return true;
  }
  return (await PermissionsAndroid.request(permission)) === PermissionsAndroid.RESULTS.GRANTED;
};
