// A spoken conversation with an agent, over `VoiceState` from `@stream-io/stream-agents/video`:
// the counterpart of iOS's StreamAgentsVoice views. Needs `@stream-io/video-client`.

export {
  DefaultVoiceViewFactory,
  VoiceView,
  type VoiceViewFactory,
  type VoiceViewProps,
} from "./voice/VoiceView.js";
export {
  DEFAULT_LISTENING_COLORS,
  VoiceIndicator,
  type VoiceIndicatorProps,
  type VoiceVisual,
} from "./voice/VoiceIndicator.js";
export { VoiceCaptions, type VoiceCaptionsProps } from "./voice/VoiceCaptions.js";
export { VoiceControls, type VoiceControlsProps } from "./voice/VoiceControls.js";
export { VoiceToolApprovalCard, type VoiceToolApprovalCardProps } from "./voice/VoiceToolApprovalCard.js";
export { VoiceGlow, type VoiceGlowProps } from "./voice/VoiceGlow.js";
export { VoiceWave, type VoiceWaveProps } from "./voice/VoiceWave.js";
export type { VoiceAgentState, VoiceGlowRendering, VoiceVisualizationProps } from "./voice/types.js";
export { useAudioLevel } from "./voice/useAudioLevel.js";
export { phaseLabel, troubleText, visualizationState } from "./voice/presence.js";
export { CallAudio } from "./voice/CallAudio.js";

// What this package hands on from the views' shared core.
export * from "./shared/voice.js";
