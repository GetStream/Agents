import { Tools } from '@stream-io/stream-agents';

import { APPROVALS, CREW_TOOLS, DISPLAY_TITLES } from './crewTools';

// A call that asks first waits for the person, which takes longer than a call should.
const APPROVAL_TIMEOUT_MS = 5 * 60 * 1000;

/**
 * The phone's tools, declared on the session. The router sends each call over the session's
 * socket, which runs it here and answers with what it returned.
 */
export const deviceTools = () => {
  // What went wrong stays on the phone: the backend's answer can name its internals.
  const tools = new Tools({ onError: () => "The tool couldn't run" });
  for (const tool of CREW_TOOLS) {
    const approval = APPROVALS[tool.name];
    tools.register({
      ...tool,
      ...(approval ? { approval, timeoutMs: APPROVAL_TIMEOUT_MS } : {}),
      displayTitle: DISPLAY_TITLES[tool.name],
      // A tool that asks first is declared as the server's, so the router asks on the reply's
      // step, where an app reopened while the call waits finds the question. It asks a client
      // tool's question there only once it can address this phone, which the SDK can't name yet.
      executor: approval ? 'server' : 'client',
    });
  }
  return tools;
};
