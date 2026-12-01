import { StreamAgentsError } from "./stream-agents-error.js";

/** The camera has shown nothing recent enough. */
export class NoFrames extends StreamAgentsError {
  constructor() {
    super(
      "The camera has shown nothing in the last few seconds; ask them to point it at what they mean again.",
    );
    this.name = "NoFrames";
  }
}
