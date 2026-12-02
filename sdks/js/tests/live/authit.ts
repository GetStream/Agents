import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import WebSocket from "ws";
import { parse } from "yaml";

import { signToken } from "../../src/backend.js";

/**
 * The auth matrix in sdks/testdata/auth/cases.yaml, run the way the Go reference runner
 * (sdks/go/authit) runs it: configured only through AUTH_IT_*, and every case this run
 * cannot do (a later stage, another mode, a missing fixture) skipped with its reason, never
 * passed. Keep the two in step: a case one runner reads differently from the other is a
 * matrix that says two things.
 */

export const MODES = ["proxy", "api_key", "noauth"] as const;
export type Mode = (typeof MODES)[number];
export const STAGES = ["T1", "T2", "T3", "T4", "T5"] as const;

const CREDENTIALS = ["server", "anonymous", "none", "unknown_key", "bad_signature", "alg_none", "expired", "forged_headers"];
const USER_KINDS = ["server_for:", "user:", "guest:", "token:"];
const TRANSPORTS = [undefined, "", "http", "ws"];

/** An app's key and what its tokens are signed with. Neither is ever printed. */
export interface App {
  key: string;
  secret: string;
}

/** The contract every SDK's live suite reads (refactor-api.md §4). */
export interface Env {
  url: string;
  routerURL: string;
  mode: Mode;
  signer: string;
  stage: string;
  /** L for a local run, S for staging. */
  where: "L" | "S";
  heavy: boolean;
  app: App;
  fixtures: Record<string, App>;
}

export interface Expect {
  statuses: number[];
  authorized: boolean;
}

export interface Step {
  as: string;
  app?: string;
  transport?: string;
  method: string;
  path: string;
  body?: unknown;
  expect: Expect;
  capture?: Record<string, string>;
  same?: Record<string, string>;
  differs?: Record<string, string>;
  differs_literal?: Record<string, string>;
  header?: string;
  repeat?: number;
}

export interface Variant {
  modes: string[];
  needs?: string[];
  skip?: string;
  steps?: Step[];
}

export interface Case {
  id: string;
  section: string;
  title: string;
  runs: string[];
  since: string;
  needs?: string[];
  gap?: boolean;
  heavy?: boolean;
  today?: Variant[];
  target?: Variant[];
}

export interface CaseFile {
  version: number;
  cases: Case[];
}

/** What a run does with one case: run steps, or skip for reason. */
export interface Plan {
  case: Case;
  target: boolean;
  steps: Step[];
  /** Why the case is skipped, empty when it runs. */
  reason: string;
  /** A known-gap case on staging, reported apart from pass and fail. */
  gap: boolean;
}

/** The matrix, from the SDK's own directory (where npm runs), or AUTH_IT_CASES. */
export function casesPath(): string {
  return process.env["AUTH_IT_CASES"] ?? resolve("..", "testdata", "auth", "cases.yaml");
}

function readExpect(raw: unknown, where: string): Expect {
  if (raw === "authorized") {
    return { statuses: [], authorized: true };
  }
  if (typeof raw === "number") {
    return { statuses: [raw], authorized: false };
  }
  if (Array.isArray(raw) && raw.every((status) => typeof status === "number")) {
    return { statuses: raw as number[], authorized: false };
  }
  throw new Error(`${where}: expect must be a status, a list of statuses or authorized`);
}

/** Reads and checks a case file. */
export function load(path = casesPath()): CaseFile {
  const raw = parse(readFileSync(path, "utf8")) as { version: number; cases: Array<Record<string, unknown>> };
  if (raw.version !== 1) {
    throw new Error(`cases: version ${raw.version}, want 1`);
  }
  const seen = new Set<string>();
  const cases = raw.cases.map((entry) => {
    const id = entry["id"] as string;
    if (!id || seen.has(id)) {
      throw new Error(`cases: missing or repeated id ${JSON.stringify(id)}`);
    }
    seen.add(id);
    const variants = (key: string): Variant[] | undefined => {
      const list = entry[key] as Array<Record<string, unknown>> | undefined;
      return list?.map((variant) => {
        const steps = (variant["steps"] as Array<Record<string, unknown>> | undefined)?.map((step) => ({
          ...(step as unknown as Step),
          expect: readExpect(step["expect"], `${id} ${String(step["method"])} ${String(step["path"])}`),
        }));
        return { ...(variant as unknown as Variant), ...(steps ? { steps } : {}) };
      });
    };
    const today = variants("today");
    const target = variants("target");
    return { ...(entry as unknown as Case), ...(today ? { today } : {}), ...(target ? { target } : {}) };
  });
  const file = { version: raw.version, cases };
  check(file);
  return file;
}

/** Refuses a file a runner would misread, as the Go runner does. */
function check(file: CaseFile): void {
  for (const c of file.cases) {
    if (!(STAGES as readonly string[]).includes(c.since)) {
      throw new Error(`${c.id}: since ${JSON.stringify(c.since)} is not a stage`);
    }
    const variants = [...(c.today ?? []), ...(c.target ?? [])];
    if (variants.length === 0) {
      throw new Error(`${c.id}: neither today nor target`);
    }
    for (const variant of variants) {
      if (!variant.modes?.length) {
        throw new Error(`${c.id}: a variant names no mode`);
      }
      for (const mode of variant.modes) {
        if (!(MODES as readonly string[]).includes(mode)) {
          throw new Error(`${c.id}: mode ${JSON.stringify(mode)}`);
        }
      }
      if (!variant.skip && !variant.steps?.length) {
        throw new Error(`${c.id}: a variant has neither steps nor skip`);
      }
      for (const step of variant.steps ?? []) {
        if (!step.method || !step.path?.startsWith("/")) {
          throw new Error(`${c.id}: step ${step.method} ${step.path}: a method and an absolute path are required`);
        }
        if (!TRANSPORTS.includes(step.transport)) {
          throw new Error(`${c.id}: step ${step.method} ${step.path}: transport ${JSON.stringify(step.transport)}`);
        }
        if (!CREDENTIALS.includes(step.as) && !USER_KINDS.some((prefix) => step.as?.startsWith(prefix))) {
          throw new Error(`${c.id}: step ${step.method} ${step.path}: credential ${JSON.stringify(step.as)}`);
        }
      }
    }
  }
}

/** Reads Env, or throws saying why the run is not configured. */
export function envFrom(vars: Record<string, string | undefined> = process.env): Env {
  const get = (name: string) => vars[name] ?? "";
  const url = get("AUTH_IT_URL").replace(/\/+$/, "");
  if (!url) {
    throw new Error("AUTH_IT_URL is not set, so there is nothing to run the matrix against");
  }
  const mode = get("AUTH_IT_MODE");
  if (!(MODES as readonly string[]).includes(mode)) {
    throw new Error(`AUTH_IT_MODE is ${JSON.stringify(mode)}: want proxy, api_key or noauth`);
  }
  const stage = get("AUTH_IT_STAGE") || "T1";
  if (!(STAGES as readonly string[]).includes(stage)) {
    throw new Error(`AUTH_IT_STAGE is ${JSON.stringify(stage)}: want T1 to T5`);
  }
  const place = get("AUTH_IT_ENV");
  if (place !== "" && place !== "local" && place !== "staging") {
    throw new Error(`AUTH_IT_ENV is ${JSON.stringify(place)}: want local or staging`);
  }
  const signer = get("AUTH_IT_SIGNER") || (mode === "noauth" ? "unsigned" : "stream-secret");
  if (signer === "es256-pem") {
    throw new Error("AUTH_IT_SIGNER=es256-pem is for routers from T2 on; this runner signs HS256 until then");
  }
  const app = { key: get("AUTH_IT_API_KEY"), secret: get("AUTH_IT_SECRET") || get("AUTH_IT_PRIVATE_KEY") };
  if (!app.key) {
    throw new Error("AUTH_IT_API_KEY is not set (in noauth, the customer id)");
  }
  if (signer !== "unsigned" && !app.secret) {
    throw new Error(`AUTH_IT_SECRET is not set, and signer ${signer} needs it`);
  }
  const fixtures: Record<string, App> = {};
  for (const name of Object.keys(vars)) {
    const match = /^AUTH_IT_FIXTURE_(.+)_API_KEY$/.exec(name);
    if (match?.[1]) {
      fixtures[match[1].toLowerCase()] = { key: get(name), secret: get(`AUTH_IT_FIXTURE_${match[1]}_SECRET`) };
    }
  }
  return {
    url,
    routerURL: get("AUTH_IT_ROUTER_URL").replace(/\/+$/, ""),
    mode: mode as Mode,
    signer,
    stage,
    where: place === "staging" ? "S" : "L",
    heavy: get("AUTH_IT_HEAVY") === "1",
    app,
    fixtures,
  };
}

/** The first thing needs asks for that env does not have, or "". A step's app is a fixture it needs. */
export function missing(env: Env, needs: string[], steps: Step[]): string {
  const all = [...needs, ...steps.filter((step) => step.app).map((step) => `fixture:${step.app}`)];
  for (const need of all) {
    if (need === "gateway") {
      if (env.mode !== "proxy") return "needs the gateway (AUTH_IT_MODE=proxy)";
    } else if (need === "router_direct") {
      if (!env.routerURL) return "needs AUTH_IT_ROUTER_URL, the router with nothing in front of it";
    } else if (need.startsWith("fixture:")) {
      const name = need.slice("fixture:".length);
      if (!env.fixtures[name]) return `needs the fixture app ${name} (AUTH_IT_FIXTURE_${name.toUpperCase()}_API_KEY)`;
    } else if (need === "restart") {
      return "needs the router restarted with other settings";
    } else if (need === "unit") {
      return "covered by unit tests";
    } else {
      return `needs ${need}, which this runner does not know`;
    }
  }
  return "";
}

const stageIndex = (stage: string) => (STAGES as readonly string[]).indexOf(stage);

/** Decides, for every case, what a run in env does with it. */
export function select(file: CaseFile, env: Env): Plan[] {
  return file.cases.map((c) => selectCase(c, env));
}

function selectCase(c: Case, env: Env): Plan {
  const plan: Plan = { case: c, target: stageIndex(env.stage) >= stageIndex(c.since), steps: [], reason: "", gap: Boolean(c.gap) && env.where === "S" };
  if (!c.runs.includes(env.where)) {
    plan.reason = `runs [${c.runs.join(" ")}], and this run is ${env.where}`;
    return plan;
  }
  if (c.heavy && !env.heavy) {
    plan.reason = "heavy: set AUTH_IT_HEAVY=1 to run it";
    return plan;
  }
  const variants = (plan.target ? c.target : c.today) ?? [];
  const which = plan.target ? `target (since ${c.since})` : "today";
  if (variants.length === 0) {
    plan.reason = `no ${which} expectation`;
    return plan;
  }
  const reasons: string[] = [];
  for (const variant of variants) {
    if (!variant.modes.includes(env.mode)) continue;
    if (variant.skip) {
      reasons.push(variant.skip);
      continue;
    }
    const lacking = missing(env, [...(c.needs ?? []), ...(variant.needs ?? [])], variant.steps ?? []);
    if (lacking) {
      reasons.push(lacking);
      continue;
    }
    plan.steps.push(...(variant.steps ?? []));
  }
  if (plan.steps.length === 0) {
    plan.reason = (reasons.length ? reasons : [`${which} has nothing for mode ${env.mode}`]).join("; ");
  }
  return plan;
}

// Headers and parameters the router and the gateway read today, as in authit/request.go.
const FORGED_APP = "authit-forged-app";
const UNKNOWN_KEY = "authit-unknown-key";
const WRONG_SECRET = "authit-not-the-app-secret";

const PLACEHOLDER = /\$\{([A-Za-z0-9_]+)\}/g;

/** Replaces ${name} with what an earlier step captured; a name nothing captured is an error. */
export function expand(text: string, captured: Record<string, string>): string {
  return text.replace(PLACEHOLDER, (_match, name: string) => {
    const value = captured[name];
    if (value === undefined) {
      throw new Error(`\${${name}} was not captured by an earlier step`);
    }
    return value;
  });
}

function expandAny(value: unknown, captured: Record<string, string>): unknown {
  if (typeof value === "string") return expand(value, captured);
  if (Array.isArray(value)) return value.map((inner) => expandAny(inner, captured));
  if (value && typeof value === "object") {
    return Object.fromEntries(Object.entries(value).map(([key, inner]) => [key, expandAny(inner, captured)]));
  }
  return value;
}

const base64url = (text: string) => Buffer.from(text).toString("base64url");

/** A token with alg none. */
function unsigned(claims: Record<string, unknown>): string {
  const payload = { ...claims, exp: Math.floor(Date.now() / 1000) + 600 };
  return `${base64url(JSON.stringify({ alg: "none", typ: "JWT" }))}.${base64url(JSON.stringify(payload))}.`;
}

/** The token a credential kind presents; none presents none. */
async function tokenFor(kind: string, user: string, secret: string): Promise<string> {
  const now = Math.floor(Date.now() / 1000);
  switch (kind) {
    case "server":
    case "server_for":
    case "unknown_key":
      return signToken({ server: true, iat: now - 5 }, secret);
    case "user":
      return signToken({ user_id: user, iat: now - 5 }, secret);
    case "guest":
      return signToken({ user_id: user, role: "guest", iat: now - 5 }, secret);
    case "anonymous":
      return signToken({ iat: now - 5 }, secret);
    case "bad_signature":
      return signToken({ server: true, iat: now - 5 }, WRONG_SECRET);
    case "alg_none":
      return unsigned({ server: true });
    case "expired":
      return signToken({ server: true, iat: now - 7200, exp: now - 3600 }, secret);
    case "token":
      return user;
    case "none":
      return "";
    default:
      throw new Error(`credential ${JSON.stringify(kind)}`);
  }
}

/** What a step presents: where it goes and how it is sent. */
export interface Credential {
  base: string;
  headers: Record<string, string>;
  query: Record<string, string>;
}

/** Builds what step presents in env's mode, with the tokens it needs signed. */
export async function credentialFor(env: Env, step: Step, captured: Record<string, string>): Promise<Credential> {
  const app = step.app ? (env.fixtures[step.app] ?? { key: "", secret: "" }) : env.app;
  const credential: Credential = { base: env.url, headers: {}, query: {} };
  const as = expand(step.as, captured);
  const cut = as.indexOf(":");
  const kind = cut < 0 ? as : as.slice(0, cut);
  const user = cut < 0 ? "" : as.slice(cut + 1);

  if (kind === "forged_headers") {
    // Around the gateway, writing what only the gateway may write.
    credential.base = env.routerURL;
    credential.headers["X-Stream-App-Id"] = FORGED_APP;
    credential.headers["Stream-Auth-Type"] = "server";
    return credential;
  }

  if (env.mode === "noauth") {
    // The router asks only which customer: kinds come from T2's claims.
    credential.headers["X-Customer-Id"] = app.key;
    const token = await tokenFor(kind, user, app.secret || WRONG_SECRET);
    if (token && env.signer !== "unsigned") {
      credential.headers["Authorization"] = `Bearer ${token}`;
    }
    return credential;
  }

  const key = kind === "unknown_key" ? UNKNOWN_KEY : app.key;
  let authType = "jwt";
  if (kind === "server" || kind === "server_for" || kind === "expired") authType = "server";
  if (kind === "anonymous" && env.mode === "proxy") authType = "anonymous";
  if (kind === "server_for") credential.headers["X-Stream-User-Id"] = user;
  const token = kind === "anonymous" && env.mode === "proxy" ? "" : await tokenFor(kind, user, app.secret);

  if (env.mode === "api_key") {
    credential.headers["X-Api-Key"] = key;
    credential.headers["Stream-Auth-Type"] = authType;
    if (token) credential.headers["Authorization"] = `Bearer ${token}`;
    // A socket carries no headers of its own in a browser: the query string says the same.
    credential.query["api_key"] = key;
    if (token) credential.query["token"] = token;
  } else {
    // Stream's own convention: the key in the query, the token bare. A backend says jwt.
    const gatewayType = authType === "server" ? "jwt" : authType;
    credential.query["api_key"] = key;
    credential.headers["stream-auth-type"] = gatewayType;
    credential.query["stream-auth-type"] = gatewayType;
    if (token) {
      credential.headers["Authorization"] = token;
      credential.query["authorization"] = token;
    }
  }
  return credential;
}

/** A step as a request in env, with the captured values filled in. */
export async function buildRequest(
  env: Env,
  step: Step,
  captured: Record<string, string>,
): Promise<{ url: URL; method: string; headers: Record<string, string>; body?: string }> {
  const credential = await credentialFor(env, step, captured);
  if (!credential.base) {
    throw new Error(`no base URL for ${step.as}`);
  }
  const url = new URL(credential.base + expand(step.path, captured));
  const headers = { ...credential.headers };
  let body: string | undefined;
  if (step.body !== undefined && step.body !== null) {
    body = JSON.stringify(expandAny(step.body, captured));
    headers["Content-Type"] = "application/json";
  }
  if (step.transport === "ws") {
    for (const [name, value] of Object.entries(credential.query)) url.searchParams.set(name, value);
    url.protocol = url.protocol.replace("http", "ws");
  } else if (env.mode === "proxy" && credential.query["api_key"]) {
    // The gateway reads the key from the query on every request.
    url.searchParams.set("api_key", credential.query["api_key"]);
  }
  return { url, method: step.method, headers, ...(body === undefined ? {} : { body }) };
}

interface Answer {
  status: number;
  headers: Headers | Record<string, string | string[] | undefined>;
  fields: Record<string, unknown> | undefined;
}

function parseFields(text: string): Record<string, unknown> | undefined {
  try {
    const parsed: unknown = JSON.parse(text);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : undefined;
  } catch {
    return undefined;
  }
}

function handshake(url: URL, headers: Record<string, string>, timeout: number): Promise<Answer> {
  return new Promise((done, fail) => {
    const socket = new WebSocket(url, { headers, handshakeTimeout: timeout });
    socket.on("open", () => {
      socket.close();
      done({ status: 101, headers: {}, fields: undefined });
    });
    socket.on("unexpected-response", (_request, response) => {
      let text = "";
      response.on("data", (chunk: Buffer) => (text += chunk.toString()));
      response.on("end", () => done({ status: response.statusCode ?? 0, headers: response.headers, fields: parseFields(text) }));
    });
    socket.on("error", (raised) => fail(new Error(`no handshake answer: ${raised.message}`)));
  });
}

function header(headers: Answer["headers"], name: string): string {
  if (headers instanceof Headers) return headers.get(name) ?? "";
  const value = headers[name.toLowerCase()];
  return Array.isArray(value) ? value.join(",") : (value ?? "");
}

/** An error answer's code and message: the parts that say why, and never a token. */
function describe(fields: Record<string, unknown> | undefined): string {
  if (!fields) return "";
  const inner = (fields["error"] as Record<string, unknown> | undefined) ?? fields;
  const { code, message } = inner as { code?: unknown; message?: unknown };
  return code === undefined && message === undefined ? "" : ` (${String(code)}: ${String(message)})`;
}

const admits = (expect: Expect, status: number) =>
  expect.authorized ? status !== 401 && status !== 403 : expect.statuses.includes(status);

const describeExpect = (expect: Expect) =>
  expect.authorized ? "authorized (not 401 or 403)" : `[${expect.statuses.join(" ")}]`;

function compare(step: Step, got: Answer, captured: Record<string, string>): string {
  if (!admits(step.expect, got.status)) {
    return `answered ${got.status}${describe(got.fields)}, want ${describeExpect(step.expect)}`;
  }
  if (step.header && !header(got.headers, step.header)) {
    return `answered ${got.status} without ${step.header}`;
  }
  const field = (name: string) => String(got.fields?.[name]);
  for (const [name, capturedAs] of Object.entries(step.same ?? {})) {
    if (field(name) !== captured[capturedAs]) return `${name} changed, want the ${capturedAs} captured before`;
  }
  for (const [name, capturedAs] of Object.entries(step.differs ?? {})) {
    if (field(name) === captured[capturedAs]) return `${name} is still the ${capturedAs} captured before`;
  }
  for (const [name, value] of Object.entries(step.differs_literal ?? {})) {
    if (field(name) === value) return `${name} is ${JSON.stringify(value)}, want any other`;
  }
  return "";
}

/**
 * Runs steps in order and throws at the first that did not go as expected. A failure names
 * the step, the status and the answer's code and message, never a token or a secret.
 */
export async function run(env: Env, steps: Step[], timeout = 30_000): Promise<void> {
  const captured: Record<string, string> = {};
  for (const [index, step] of steps.entries()) {
    const times = Math.max(step.repeat ?? 1, 1);
    const name = `step ${index + 1} (${step.method} ${step.path} as ${step.as}`;
    for (let attempt = 0; attempt < times; attempt++) {
      let got: Answer;
      try {
        const request = await buildRequest(env, step, captured);
        if (step.transport === "ws") {
          got = await handshake(request.url, request.headers, timeout);
        } else {
          const response = await fetch(request.url, {
            method: request.method,
            headers: request.headers,
            ...(request.body === undefined ? {} : { body: request.body }),
            signal: AbortSignal.timeout(timeout),
          });
          got = { status: response.status, headers: response.headers, fields: parseFields(await response.text()) };
        }
      } catch (raised) {
        throw new Error(`${name}): ${(raised as Error).message}`);
      }
      const problem = compare(step, got, captured);
      if (problem) {
        const of = times > 1 ? `, attempt ${attempt + 1} of ${times}` : "";
        throw new Error(`${name}${of}): ${problem}`);
      }
      for (const [capturedAs, field] of Object.entries(step.capture ?? {})) {
        const value = got.fields?.[field];
        if (typeof value !== "string" || !value) {
          throw new Error(`${name}): no ${JSON.stringify(field)} to capture as ${capturedAs}`);
        }
        captured[capturedAs] = value;
      }
    }
  }
}
