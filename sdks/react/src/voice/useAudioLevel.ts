import { AudioLevel } from "@stream-io/stream-agents/video";
import { useCallback, useEffect, useRef } from "react";

/**
 * Reads the live level of a `MediaStream`'s audio, such as a microphone from
 * `getUserMedia({ audio: true })` or a remote participant's track, for `VoiceWave` and
 * `VoiceGlow`'s `audioLevel`.
 *
 * Returns a stable getter that measures the level when called, from 0 to 1, so a visualization
 * reading it once a frame re-renders nothing. It returns `null` while there is no stream or the
 * browser has no Web Audio, which lets the visualization animate speech on its own.
 *
 * The audio graph is torn down when the stream changes and on unmount; the stream's tracks are
 * left running, since they belong to the caller.
 */
export const useAudioLevel = (stream: MediaStream | null | undefined) => {
  const level = useRef<AudioLevel | null>(null);

  useEffect(() => {
    const reading = new AudioLevel(stream ?? undefined);
    level.current = reading;
    return () => {
      level.current = null;
      reading.stop();
    };
  }, [stream]);

  return useCallback((): number | null => level.current?.read() ?? null, []);
};
