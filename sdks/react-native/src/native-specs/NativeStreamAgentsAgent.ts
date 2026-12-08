import type { TurboModule } from "react-native";
import { TurboModuleRegistry } from "react-native";

/**
 * Codegen spec of the native module behind the agent views: this install's identifier and the
 * sign-ins of tool calls.
 */
export interface Spec extends TurboModule {
  /** This install's identifier, created on first use and kept in storage that isn't backed up. */
  installId(): string;
  /**
   * Opens `url` in the platform's web authentication session and resolves with the URL the page
   * handed back to `callbackScheme`, or an empty string when the person closed it. Rejects when
   * the session couldn't be opened.
   */
  openAuthSession(url: string, callbackScheme: string): Promise<string>;
}

// `get` rather than `getEnforcing`, so importing the package never throws in an app built without
// its native code, such as one that has not rebuilt since installing it.
export default TurboModuleRegistry.get<Spec>("StreamAgentsAgent");
