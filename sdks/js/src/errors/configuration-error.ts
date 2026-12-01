import { StreamAgentsError } from "./stream-agents-error.js";

/**
 * The SDK was asked for something that cannot work as asked: it was configured in a way that
 * cannot work, a call was made with something missing or refused before it was sent, or what
 * the router answered shows the call cannot be made, such as an agent config by a name nothing
 * is stored under. Kept apart from `RouterError` because the fix is in the call, not at the
 * other end, and making it again as it is would fail the same way.
 */
export class ConfigurationError extends StreamAgentsError {
  constructor(message: string) {
    super(message);
    this.name = "ConfigurationError";
  }
}
