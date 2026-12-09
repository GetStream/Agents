export { VoiceGlow, type VoiceGlowProps } from "./voice/VoiceGlow";
export { VoiceWave, type VoiceWaveProps } from "./voice/VoiceWave";
export type { VoiceAgentState, VoiceVisualizationProps } from "./voice/types";
export { DefaultVoiceViewFactory, VoiceView, type VoiceViewFactory, type VoiceViewProps } from "./voice/VoiceView";
export {
  DEFAULT_LISTENING_COLORS,
  VoiceIndicator,
  type VoiceIndicatorProps,
  type VoiceVisual,
} from "./voice/VoiceIndicator";
export { VoiceCaptions, type VoiceCaptionsProps } from "./voice/VoiceCaptions";
export { VoiceControls, type VoiceControlsProps } from "./voice/VoiceControls";
export { VoiceToolApprovalCard, type VoiceToolApprovalCardProps } from "./voice/VoiceToolApprovalCard";
export { phaseLabel, troubleText, visualizationState } from "./voice/presence";

// What this package hands on from the views' shared core.
export * from "./shared/voice";
