/**
 * Stream Video for `session.video()` and `VoiceSession`, opted into by importing this once:
 *
 * ```ts
 * import { VoiceSession } from "@stream-io/stream-agents/video";
 * ```
 *
 * Its own entry point so `@stream-io/video-client` is resolved only for an app that asked for it.
 */

import { StreamVideoClient } from "@stream-io/video-client";

import { registerVideo } from "./stream.js";

registerVideo(StreamVideoClient);

export { VoiceSession, type VoiceSessionState, type VoiceStatus } from "./voice-session.js";
export {
  VoiceState,
  type VoiceStatePreviewOptions,
  type VoiceStateValue,
  type VoiceToolApproval,
  type VoiceTrouble,
} from "./voice-state.js";
export {
  AudioLevel,
  type OnCallPhase,
  type VoiceCaption,
  VoiceCaptionTracker,
  VoiceMeter,
  type VoicePhase,
  VoicePresence,
  levelFromRms,
  rootMeanSquare,
  samePhase,
  sentenceIn,
} from "./voice-presence.js";
