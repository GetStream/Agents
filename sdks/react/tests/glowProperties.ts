/**
 * The custom properties the stylesheet reads but leaves to the voice views, which set them on the
 * elements as they animate. styles.test.ts lets the stylesheet read them undefined;
 * voice.test.tsx checks the views do set each one.
 */
export const SET_BY_THE_VIEWS: ReadonlySet<string> = new Set([
  "--str-agents__glow-amp",
  "--str-agents__glow-direction",
  "--str-agents__glow-dist",
  "--str-agents__glow-level",
  "--str-agents__glow-mask",
  "--str-agents__glow-period",
  "--str-agents__glow-reach",
  "--str-agents__glow-start",
  "--str-agents__glow-sway-period",
]);
