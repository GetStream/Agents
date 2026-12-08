import type { VoiceCaption } from "@stream-io/stream-agents/video";

import { cx } from "../internal/utils.js";

export type VoiceCaptionsProps = {
  /**
   * What is being said, a sentence at a time, and whether it shows: while it is said, and a
   * moment after. It fades otherwise.
   */
  readonly caption: VoiceCaption | undefined;
  readonly className?: string | undefined;
};

/** Closed captions of the call: the sentence being said, the person's set apart from the agent's. */
export const VoiceCaptions = ({ caption, className }: VoiceCaptionsProps) => (
  <div className={cx("str-agents__voice-captions", className)}>
    <p
      className={cx(
        "str-agents__voice-captions__text",
        caption?.isPerson && "str-agents__voice-captions__text--person",
        caption?.isVisible && "str-agents__voice-captions__text--visible",
      )}
    >
      {caption?.text ?? ""}
    </p>
  </div>
);
