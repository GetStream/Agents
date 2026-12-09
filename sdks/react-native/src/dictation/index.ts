export { dictationStore, type DictationStoreState } from "./store";
export { useDictation, type UseDictationOptions } from "./useDictation";
export { useDictationAudioLevel } from "./useDictationAudioLevel";
export { useDictationState } from "./useDictationState";
export { useDictationTranscript } from "./useDictationTranscript";
export { type DictationLevel, isDictationAvailable } from "../native/dictation";
export type {
  DictationError,
  DictationStartOptions,
  DictationStateValue,
} from "../native-specs/NativeStreamAgentsDictation";
