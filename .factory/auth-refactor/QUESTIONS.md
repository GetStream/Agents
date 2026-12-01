# Questions (answer before the stage that needs them starts)

Recommended option first. Record the answer and the date under each question.
Tasks link here by number, and numbers are stable. Answered questions keep their text.

## Answered

**Q0a. How do SDKs survive the T2 wire flip with no compatibility shims?**
(a) The hand-written transport of all 10 SDKs moves in T2 with the router and gateway; later
stages only regenerate. (b) The router and gateway accept both formats from T2 to T4. (c) Only
Go, Python and JS move in T2.

*Answered 2026-12-01 (tommaso): (a).*

**Q0b. Are Ampere and Volt, which call `/v1/ops/*` and send the manage keys, in scope?**
(a) Yes, in the Management API stage (T3). (b) Out of scope, flagged.

*Answered 2026-12-01 (tommaso): (a).*

## Auth (needed by T2)

**Q1. Who signs a guest token the router mints?**

It depends on auth backend:

`api_key` -> router does
`custom` -> auth needs an interface method to do that so custom auth can handle it
`proxy` -> gateway does it, router returns an error if the endpoint is reached

In our gateway, we create a Stream chat guest token and return it to the client. Probably the best is to make an API call to chat so we don't need to duplicate code and we respect the configuration.

**Q2. How does a backend behind the gateway act for user X once `X-Stream-User-Id` is gone?**

Server token with `kind`: `server` and `user_id`: set to the user id

**Q3. Where does a WS token travel on each hop?**
- The spec says SDKs send the token in `Sec-WebSocket-Protocol`. It also says "the proxy auth
  expects `Authorization` header to be used for WS as well".
- Browsers cannot set `Authorization` on a WebSocket.

- (a) SDK → gateway uses the subprotocol. The gateway verifies the token and sends
  `Authorization: Bearer <proxy jwt>` upstream. The router in `proxy` mode reads only
  `Authorization`; in `api_key`/`noauth` mode it reads the subprotocol.

**Q4. What is the exact subprotocol format?**

`Sec-WebSocket-Protocol: stream-agents.v1, stream-auth.<jwt>`. The server echoes
  `stream-agents.v1` only.
  - A JWT is base64url plus dots, which are valid token characters.
  - Size limits are checked in T2 (proxies cap header size; a token with many usage categories
    may exceed them).

**Q5. How does the gateway decide `kind: guest`?**
Look up `guest-` ids in the router through the manage API


**Q6. Where does the organization's KYC status go?**
The gateway sends `X-Stream-Organization-KYC` today (chat#21743), and the spec does not mention it.
- (a) In the same `agent.sync` org upsert as `tier` (`organizations.kyc_verified`).
- (b) As a JWT claim on every request.

(a), alongside `tier`, if possible even better to have ampere -> management set the kyc_verified transactionally when this is changed by staff users

## Webhooks (needed by T4)

**Q7. Who verifies Stream Chat/Video webhook signatures once `X-Stream-Hook-App` is gone?**
The gateway checks the signature with the app secret today (`hooks.go`), and the spec says each
handler "verifies its own proof".
- (a) The router verifies it with the app's Stream secret, pulled through the server-token path
  and cached.
- (b) The gateway keeps verifying and forwards a signed `kind: server` proxy JWT naming the app.

(b) for hosted, because the router never holds app secrets behind the gateway. Self-hosted verifies in the router.

## Follow-ups from the answers (needed by T2)

These come from Q1 + Q5 meeting today's code. `chatguests.go` documents that chat's
`POST /guest` needs no credential, mints `guest-<uuid>-<caller's id>` with **no expiry and no role**,
and that the gateway counts or refuses such tokens (`chatGuestsLog`/`chatGuestsRefuse`, guardrail P2).

**Q9. In proxy mode, which chat call does the gateway make to mint a guest?**
- (a) A server-side chat call:
  - the gateway, with the app secret, upserts the user with `role: guest` and mints an **expiring** token (24h, as the router does today);
  - the id stays `guest-<32 hex>`;
  - chat's guest settings (guest access on/off, the role's permissions) are still respected, because chat refuses the role when the app disables guests.
- (b) Chat's public `POST /guest` as it is. Its tokens never expire and carry no role, so P2 would have to allow them, and they could not be told apart from anyone else's chat guests.

Recommended: (a).

*Answered 2026-12-01 (tommaso): left broken for now (known gap, with Q10 and Q11).*

**Q10. In proxy mode, what happens to the rest of the guest lifecycle?** Today's router covers more than the mint:
- the 60/hour address limit;
- `refresh_secret` renewal with replay protection;
- the returning guest proven by the backend or by their own token;
- `claim`.

Options:
- (a) The gateway does the address limit and the refresh-secret renewal, keeping the secrets in its own Redis. `claim` stays on the router (server-only), keyed by guest id.
- (b) The gateway mints the token only. Guests in proxy mode renew by minting a new guest, so a conversation is carried over only by `claim` from a backend. The address limit stays in the gateway.

Recommended: (a). It keeps G4–G8 true for hosted apps, and the SDKs see one contract in every mode.

*Answered 2026-12-01 (tommaso): left broken for now. Guests in proxy mode are a known gap (README "Known gaps").*

**Q11. How does the gateway's guest lookup (Q5) find a guest the router never minted?**
In proxy mode the gateway mints, so the router has no `Users` row for that guest.
- (a) The gateway registers each guest it mints through the manage API (`PUT /v1/manage/apps/{app_id}/guests/{id}`). The Q5 lookup then reads that row, and the gateway caches it (positive answers until the token expires, negative ones briefly).
- (b) The gateway decides `kind: guest` from the token's `role: guest` claim and makes no lookup. With Q9 (a), the gateway itself put that role in the token.

Recommended: (a), as Q5 asked, with the role check as a fast path once Q9 (a) is in.

*Answered 2026-12-01 (tommaso): left broken for now (known gap, with Q9 and Q10).*

**Q12. In `api_key` mode, which key does the router sign guest tokens with?**
It holds only the apps' ES256 public keys.
- (a) A router-held ES256 guest key, `ROUTER_AUTH_GUEST_SIGNING_KEYS` (`kid:pem,...`, from the KEK keyring). The `api_key` verifier accepts a token signed by the app's key **or** by a guest key, and only with `kind: guest`.
- (b) One key pair per app, made at `router keys create`.

Recommended: (a).
- **`custom`:** `auth.Authenticator` gains `MintGuest(ctx, app, guest) (token string, expires time.Time, err error)`. A custom backend that does not implement it answers 501 on guest mint.
- **`noauth`:** unsigned tokens with `kind: guest`.

*Answered 2026-12-01 (tommaso): (a), noting that guest auth becomes very backend-specific.*

Consequence, kept deliberately:
- **What differs per backend** is only who signs the guest token:
  - the router's guest key (`api_key`);
  - `MintGuest` (`custom`);
  - nothing (`noauth`);
  - not yet anything behind the gateway (`proxy`, known gap).
- **What stays the same for SDKs:**
  - the endpoint (`POST /v1/agents/guests?api_key=`, no Authorization);
  - the response (`id`, `token`, `expires_at`, `refresh_secret`);
  - the token's `kind: guest`;
  - refresh and claim.
- **How the harness checks it:** the same G rows run against every backend that mints, so the variation cannot leak into the client contract.

## Process

**Q8. Is the staging DB snapshot before T1's table drops a human step?**
Yes: whoever runs the T1 staging migrate takes and records the snapshot. The agent asks and waits.
