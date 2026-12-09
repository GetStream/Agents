import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";

/** The class names that are set, joined: the package's own `clsx`. */
export const cx = (...names: readonly (string | false | null | undefined)[]): string =>
  names.filter(Boolean).join(" ");

/** `useLayoutEffect` in a browser, `useEffect` under server rendering, where it would warn. */
export const useIsomorphicLayoutEffect = typeof window === "undefined" ? useEffect : useLayoutEffect;

/**
 * A callback whose identity never changes and that always calls the latest `callback`, for a
 * function passed down or listed as an effect's dependency.
 */
export const useStableCallback = <A extends unknown[], R>(callback: (...args: A) => R): ((...args: A) => R) => {
  const ref = useRef(callback);
  ref.current = callback;
  return useCallback((...args: A) => ref.current(...args), []);
};

const REDUCED_MOTION = "(prefers-reduced-motion: reduce)";

/** Whether the person asked for less motion, read once. */
export const prefersReducedMotion = (): boolean =>
  typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia(REDUCED_MOTION).matches;

const subscribeToReducedMotion = (onChange: () => void) => {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") {
    return () => undefined;
  }
  const query = window.matchMedia(REDUCED_MOTION);
  query.addEventListener("change", onChange);
  return () => query.removeEventListener("change", onChange);
};

/** Whether the person asked for less motion, following their setting as it changes. */
export const useReducedMotion = (): boolean =>
  useSyncExternalStore(subscribeToReducedMotion, prefersReducedMotion, () => false);

/** `Date.now()`, read again every `intervalMs` while `active`. */
export const useNow = (active: boolean, intervalMs = 1000): number => {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) {
      return;
    }
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), intervalMs);
    return () => clearInterval(timer);
  }, [active, intervalMs]);
  return now;
};


/** Whether `value` is a JSON object, rather than an array, null or a scalar. */
export const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const unit = (locale: string, value: number, name: "minute" | "second") => {
  try {
    return new Intl.NumberFormat(locale, { style: "unit", unit: name, unitDisplay: "narrow" }).format(value);
  } catch {
    return `${value}${name === "minute" ? "m" : "s"}`;
  }
};

/** A whole number of seconds as minutes and seconds, in narrow units: "7s", "1m 5s". */
export const formatMinutesAndSeconds = (totalSeconds: number, locale = "en"): string => {
  const seconds = Math.max(0, Math.floor(totalSeconds));
  const minutes = Math.floor(seconds / 60);
  const rest = seconds % 60;
  if (minutes === 0) {
    return unit(locale, rest, "second");
  }
  if (rest === 0) {
    return unit(locale, minutes, "minute");
  }
  return `${unit(locale, minutes, "minute")} ${unit(locale, rest, "second")}`;
};

/** A tool call's duration: tenths below a second ("0.4s"), then minutes and seconds. */
export const formatCallDuration = (durationSeconds: number, locale = "en"): string =>
  durationSeconds < 1
    ? unit(locale, Math.round(durationSeconds * 10) / 10, "second")
    : formatMinutesAndSeconds(Math.round(durationSeconds), locale);
