import { NativeEventEmitter, Platform } from "react-native";

import NativeStreamAgentsDictation, {
  type DictationError,
  type DictationResult,
  type DictationStartOptions,
  type DictationState,
} from "../native-specs/NativeStreamAgentsDictation";

// Event names emitted by the native module (see `StreamAgentsDictation.mm` and
// `StreamAgentsDictationController.kt`).
const ON_STATE_EVENT = "StreamAgentsDictationOnState";
const ON_RESULT_EVENT = "StreamAgentsDictationOnResult";
const ON_ERROR_EVENT = "StreamAgentsDictationOnError";
const ON_LEVEL_EVENT = "StreamAgentsDictationOnLevel";

/** The microphone's level while dictation listens, from 0 to 1. */
export type DictationLevel = { level: number };

let eventEmitter: NativeEventEmitter | undefined;
const getEventEmitter = () => {
  if (!eventEmitter && NativeStreamAgentsDictation) {
    eventEmitter = new NativeEventEmitter(NativeStreamAgentsDictation);
  }
  return eventEmitter;
};

const noop = () => {};

/**
 * Whether the native dictation module is part of this build. It is always compiled in on Android;
 * on iOS add `$StreamAgentsEnableDictation = true` to the `Podfile` (or use the package's Expo
 * config plugin) and run `pod install`.
 *
 * @returns True when the native module is present.
 */
export const isDictationAvailable = () => NativeStreamAgentsDictation != null;

let hasWarnedAboutMissingModule = false;
export const warnIfDictationUnavailable = () => {
  if (!__DEV__ || hasWarnedAboutMissingModule || isDictationAvailable()) {
    return;
  }
  hasWarnedAboutMissingModule = true;
  console.warn(
    Platform.OS === "ios"
      ? "[@stream-io/stream-agents-react-native] Dictation is not compiled into this build, so the speech-to-text button is hidden. Add `$StreamAgentsEnableDictation = true` to your Podfile (Expo: add the `@stream-io/stream-agents-react-native` config plugin) and run `pod install`."
      : "[@stream-io/stream-agents-react-native] Dictation is not available in this build, so the speech-to-text button is hidden.",
  );
};

export const nativeDictation = {
  start(options?: DictationStartOptions) {
    NativeStreamAgentsDictation?.start(options);
  },
  stop() {
    NativeStreamAgentsDictation?.stop();
  },
  cancel() {
    NativeStreamAgentsDictation?.cancel();
  },
  isRecording() {
    return NativeStreamAgentsDictation?.isRecording() ?? false;
  },
  addResultListener(listener: (result: DictationResult) => void) {
    const sub = getEventEmitter()?.addListener(ON_RESULT_EVENT, (event) =>
      listener(event as DictationResult),
    );
    return sub ? () => sub.remove() : noop;
  },
  addStateListener(listener: (payload: DictationState) => void) {
    const sub = getEventEmitter()?.addListener(ON_STATE_EVENT, (event) =>
      listener(event as DictationState),
    );
    return sub ? () => sub.remove() : noop;
  },
  addErrorListener(listener: (payload: DictationError) => void) {
    const sub = getEventEmitter()?.addListener(ON_ERROR_EVENT, (event) =>
      listener(event as DictationError),
    );
    return sub ? () => sub.remove() : noop;
  },
  /** The microphone's level while dictation listens, about 10 to 30 times a second. */
  addLevelListener(listener: (payload: DictationLevel) => void) {
    const sub = getEventEmitter()?.addListener(ON_LEVEL_EVENT, (event) =>
      listener(event as DictationLevel),
    );
    return sub ? () => sub.remove() : noop;
  },
};
