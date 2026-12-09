// The A2UI renderer for `AIUIHost`, on the A2UI core the app installs (`@a2ui/web_core`): its own
// entry point, so an app whose agent never writes A2UI doesn't bundle the A2UI core.
export {
  A2UI_DEFAULT_CATALOG_ID,
  A2UI_WEB_CATALOG_ID,
  type A2UIError,
  type A2UIRendererOptions,
  createA2UIRenderer,
} from "./a2ui/A2UIRenderer";
export { A2UI_VERSION } from "./a2ui/A2UIStream";
export {
  A2UI_PROTOCOL_OVERVIEW,
  type A2UIInstructionsConfig,
  A2UIInstructionsError,
} from "./a2ui/A2UIInstructions";
export { a2uiInstructions, a2uiProblems } from "./a2ui/instructions";
export { A2UIChild, A2UIChildren } from "./a2ui/A2UISurface";
export { A2UI_BASIC_COMPONENTS } from "./a2ui/components/basicComponents";
export type { A2UIComponentProps, A2UIComponents, A2UIIcon, A2UIIcons } from "./a2ui/components/types";

// What this package hands on from the views' shared core.
export * from "./shared/a2ui";
