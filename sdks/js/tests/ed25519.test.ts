import assert from "node:assert/strict";
import crypto from "node:crypto";
import { describe, it } from "node:test";
import { Backend, REDACTED } from "../src/backend.js";

function generateEd25519Pair() {
  const { publicKey, privateKey } = crypto.generateKeyPairSync("ed25519");
  return {
    publicKey,
    privateKeyPem: privateKey.export({ type: "pkcs8", format: "pem" }).toString(),
  };
}

function verifyBearer(authHeader: string | undefined, publicKey: crypto.KeyObject): Record<string, unknown> {
  if (!authHeader?.startsWith("Bearer ")) {
    assert.fail(`expected Bearer header, got ${authHeader}`);
  }
  const token = authHeader.slice("Bearer ".length);
  const [rawHeader, rawPayload, rawSig] = token.split(".");
  assert.ok(rawHeader && rawPayload && rawSig, "expected 3 JWT segments");
  const header = JSON.parse(Buffer.from(rawHeader, "base64url").toString("utf8")) as { alg: string };
  assert.equal(header.alg, "EdDSA");
  const ok = crypto.verify(null, Buffer.from(`${rawHeader}.${rawPayload}`), publicKey, Buffer.from(rawSig, "base64url"));
  assert.equal(ok, true, "Ed25519 signature must verify");
  return JSON.parse(Buffer.from(rawPayload, "base64url").toString("utf8")) as Record<string, unknown>;
}

describe("Ed25519 JWT auth", () => {
  it("signs server EdDSA JWT with Bearer header and api_key query param", async () => {
    const { publicKey, privateKeyPem } = generateEd25519Pair();
    const backend = new Backend({
      url: "http://localhost:8080",
      apiKey: "pub-key",
      customerId: "org-1",
      appId: "app-1",
      privateKey: privateKeyPem,
      team: "sales",
      usageCategories: ["support"],
    });

    assert.equal(backend.serverSide, true);
    assert.equal(backend.toJSON().privateKey, REDACTED);
    assert.deepEqual(backend.query(), { api_key: "pub-key" });

    const headers = await backend.headers();
    assert.equal(headers["api_key"], undefined);
    assert.equal(headers["X-Api-Key"], undefined);

    const claims = verifyBearer(headers["Authorization"], publicKey);
    assert.equal(claims.customer_id, "org-1");
    assert.equal(claims.app_id, "app-1");
    assert.equal(claims.kind, "server");
    assert.equal(claims.team, "sales");
    assert.deepEqual(claims.usage_categories, ["support"]);
  });

  it("signs client EdDSA JWT when userId is set and attaches api_key on socketURL", async () => {
    const { publicKey, privateKeyPem } = generateEd25519Pair();
    const backend = new Backend({
      url: "https://router.example.com",
      apiKey: "pub-key",
      customerId: "org-1",
      appId: "app-1",
      userId: "user-42",
      privateKey: privateKeyPem,
    });

    const socketHeaders = await backend.socketHeaders();
    const claims = verifyBearer(socketHeaders?.["Authorization"], publicKey);
    assert.equal(claims.kind, "authenticated");
    assert.equal(claims.user_id, "user-42");

    const wsUrl = new URL(await backend.socketURL("/v1/dispatch", { capacity: "4" }));
    assert.equal(wsUrl.protocol, "wss:");
    assert.equal(wsUrl.searchParams.get("api_key"), "pub-key");
    assert.equal(wsUrl.searchParams.get("capacity"), "4");
  });
});
