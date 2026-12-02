import { StreamAgentsError } from "./stream-agents-error.js";

/**
 * A reader of `session.events()` fell so far behind that events it had not read were dropped.
 *
 * Thrown by the loop rather than ending it, because a loop that simply ended would look like
 * the conversation ending while it goes on. Turns and tool calls are never among what is lost:
 * the session answers those itself, and its stores (`session.conversation`, `session.state`)
 * hold what it said. Read those, or start reading `events()` again from now.
 */
export class EventsOverrunError extends StreamAgentsError {
  /** How many events the reader was behind when its loop was ended. */
  readonly behind: number;

  constructor(behind: number) {
    super(`a reader of events() fell ${behind} events behind, so the oldest it had not read were dropped`);
    this.name = "EventsOverrunError";
    this.behind = behind;
  }
}
