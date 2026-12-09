import { Tools } from '@stream-io/stream-agents';

/**
 * The phone's tools, declared on the session. The router sends each call over the session's
 * socket, which runs it here and answers with what it returned.
 *
 * One for now: what only this phone knows, its date, clock, time zone and language. The same
 * tool, by the same name, as the iOS, Android and web assistants, whose instructions call it
 * before a plan with dates.
 */
export const deviceTools = () => {
  const tools = new Tools();
  tools.register({
    description:
      "The person's current date, local time, timezone and language. Call it before answering anything that depends on today or the time.",
    // What a call says it is doing on the reply's step.
    displayTitle: "Checking your phone's time",
    executor: 'client',
    name: 'get_local_context',
    parameters: { properties: {}, type: 'object' },
    run: () => {
      const now = new Date();
      const { locale, timeZone } = Intl.DateTimeFormat().resolvedOptions();
      return { language: locale, local: now.toString(), timeZone, utc: now.toISOString() };
    },
  });
  return tools;
};
