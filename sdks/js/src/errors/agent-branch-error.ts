import type { BranchErrorCode } from "../branches.js";
import { StreamAgentsError } from "./stream-agents-error.js";

/**
 * Why a regenerate, an edit, a question or a ‹ i/n › switch couldn't go through, in words to
 * show the person. `cause` is the router's error, when it was one.
 */
export class AgentBranchError extends StreamAgentsError {
  /**
   * The router's code, or one of the transport's own: `not_branchable` for a message without a
   * place among alternatives, one from before branches, one typed during a call, or one somebody
   * else wrote; `branch_switched` for a question, a regenerate or an edit that was not sent
   * because the page came to show another version than the one it was asked on before it went.
   */
  readonly code: BranchErrorCode | "not_branchable" | "branch_switched";

  constructor(code: BranchErrorCode | "not_branchable" | "branch_switched", cause?: unknown) {
    super(BRANCH_ERROR_TEXT[code], cause === undefined ? undefined : { cause });
    this.name = "AgentBranchError";
    this.code = code;
  }
}

const BRANCH_ERROR_TEXT: Record<BranchErrorCode | "not_branchable" | "branch_switched", string> = {
  not_branchable:
    "This message is from before replies could be regenerated or edited, or was written during a call, so it can't be branched",
  branch_switched: "Another version of the conversation was shown before this could be sent, so it wasn't: send it again",
  branch_limit_reached: "This conversation can't be regenerated or edited any more: continue in a new chat",
  branch_too_long: "This version of the conversation is too long to continue from: continue in a new chat",
  branch_unavailable: "This version of the conversation is no longer available",
};
