// The renderer of A2UI 1.0 for `AIUIHost`, on the A2UI packages the app installs
// (`@a2ui/web_core` and `@a2ui/react`), which load when a reply first shows A2UI.
export {
  A2UI_DEFAULT_CATALOG_ID,
  A2UI_LEGACY_CATALOG_ID,
  type A2UIBasicComponent,
  type A2UIBasicComponentName,
  type A2UIError,
  type A2UIRendererOptions,
  createA2UIRenderer,
} from "./a2ui/A2UIRenderer.js";
export { A2UI_VERSION } from "./a2ui/A2UIStream.js";
export {
  A2UI_PROTOCOL_OVERVIEW,
  type A2UIInstructionsConfig,
  A2UIInstructionsError,
  a2uiInstructions,
  a2uiProblems,
} from "./a2ui/A2UIInstructions.js";

// What this package hands on from the views' shared core.
export * from "./shared/a2ui.js";
