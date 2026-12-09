// The renderer of OpenUI for `AIUIHost`, on the OpenUI packages the app installs
// (`@openuidev/react-lang`, `@openuidev/react-ui` and `zod`), which load when a reply first
// shows OpenUI.
export {
  createOpenUIRenderer,
  OPENUI_FENCE,
  type OpenUIError,
  openUIInstructions,
  type OpenUIRendererOptions,
} from "./openui/OpenUIRenderer.js";
export type { OpenUILibrary } from "./openui/runtime.js";
