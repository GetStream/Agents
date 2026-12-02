import { describe, it } from "node:test";

import { envFrom, load, run, select, type Env } from "./authit.js";

/**
 * The auth matrix (sdks/testdata/auth/cases.yaml) against the deployment AUTH_IT_* names.
 * Without AUTH_IT_URL it skips as a whole, so it never fails a laptop with nothing running.
 * Locally: `localdev agents exec -org <name> -- npm run test:auth`.
 */
let env: Env | undefined;
let unconfigured: string | false = false;
try {
  env = envFrom();
} catch (raised) {
  unconfigured = (raised as Error).message;
}

describe("the auth matrix", { skip: unconfigured }, () => {
  if (!env) return;
  const configured = env;
  for (const plan of select(load(), configured)) {
    it(`${plan.case.id} ${plan.case.title}`, { skip: plan.reason || false }, async (t) => {
      try {
        await run(configured, plan.steps);
      } catch (raised) {
        // A known gap is reported apart from pass and fail: skipped, with what happened.
        if (plan.gap) {
          t.skip(`known gap (guests through the gateway): ${(raised as Error).message}`);
          return;
        }
        throw new Error(`${plan.case.title}: ${(raised as Error).message}`);
      }
      if (plan.gap) {
        t.skip(`known gap now passes: take the gap marker off ${plan.case.id}`);
      }
    });
  }
});
