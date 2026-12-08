// A spoken conversation with an agent, over `VoiceSession` from `@stream-io/stream-agents/video`:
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
export { useVoicePresence, type VoicePresenceValue } from "./voice/useVoicePresence.js";
export { phaseLabel, troubleText, visualizationState, type VoicePhase, VoicePresence } from "./voice/presence.js";
export { sentenceIn, type VoiceCaption, VoiceCaptionTracker } from "./voice/captions.js";
export { VoiceMeter } from "./voice/voiceMeter.js";
export { CallAudio } from "./voice/CallAudio.js";
