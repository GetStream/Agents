import type { ToolApprovalRequest } from "@stream-io/stream-agents";
import type { AIToolApproval } from "@stream-io/stream-agents/chat";
import { useState } from "react";

import { cx } from "../internal/utils.js";
import { ToolApprovalCard } from "../tools/ToolApprovalCard.js";

export type VoiceToolApprovalCardProps = {
  /** What a tool asks before it runs. */
  readonly request: ToolApprovalRequest;
  /**
   * Answers it, such as `voice.session.decide(request.id, { allowed })`. A throw shows that the
   * answer was not sent, with the buttons to answer again.
   */
  readonly onDecide: (allowed: boolean) => void;
  readonly className?: string | undefined;
};

/**
 * A tool's question, asked over the call: the tool runs only once it is allowed. The counterpart
 * of iOS's `VoiceToolApprovalCard`.
 */
export const VoiceToolApprovalCard = ({ className, onDecide, request }: VoiceToolApprovalCardProps) => {
  const [sending, setSending] = useState({ isSending: false, failed: false });
  const approval: AIToolApproval = {
    id: request.id,
    title: request.approval.title,
    message: request.approval.message ?? "",
    reason: request.reason || undefined,
    allowTitle: request.approval.allowTitle,
    declineTitle: request.approval.declineTitle,
    decision: undefined,
    ...sending,
  };
  return (
    <ToolApprovalCard
      approval={approval}
      className={cx("str-agents__voice-tool-approval", className)}
      onDecide={(allowed) => {
        setSending({ isSending: true, failed: false });
        try {
          onDecide(allowed);
        } catch {
          setSending({ isSending: false, failed: true });
        }
      }}
    />
  );
};
