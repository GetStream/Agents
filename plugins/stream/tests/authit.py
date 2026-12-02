"""The auth matrix in sdks/testdata/auth/cases.yaml, run the way the Go reference runner
(sdks/go/authit) runs it.

It is configured only through AUTH_IT_*, and every case a run cannot do (a later stage,
another mode, a missing fixture) is skipped with its reason, never passed. Keep it in step
with the Go and JS runners: a case one runner reads differently from another is a matrix
that says two things.
"""

from __future__ import annotations

import base64
import hashlib
import hmac
import json
import os
import re
import time
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Mapping
from urllib.parse import urlencode, urlsplit, urlunsplit, parse_qsl

import aiohttp
import yaml

MODES = ("proxy", "api_key", "noauth")
STAGES = ("T1", "T2", "T3", "T4", "T5")
CREDENTIALS = (
    "server",
    "anonymous",
    "none",
    "unknown_key",
    "bad_signature",
    "alg_none",
    "expired",
    "forged_headers",
)
USER_KINDS = ("server_for:", "user:", "guest:", "token:")
TRANSPORTS = (None, "", "http", "ws")

# What the router and the gateway read today, as in authit/request.go.
FORGED_APP = "authit-forged-app"
UNKNOWN_KEY = "authit-unknown-key"
WRONG_SECRET = "authit-not-the-app-secret"

CASES_PATH = (
    Path(__file__).resolve().parents[3] / "sdks" / "testdata" / "auth" / "cases.yaml"
)


class NotConfigured(Exception):
    """The environment names no deployment to run the matrix against, or names it badly."""


@dataclass(frozen=True)
class App:
    """An app's key and what its tokens are signed with. Neither is ever printed."""

    key: str
    secret: str = field(repr=False)


@dataclass(frozen=True)
class Env:
    """The contract every SDK's live suite reads (refactor-api.md §4)."""

    url: str
    mode: str
    stage: str
    where: str
    signer: str
    app: App
    router_url: str = ""
    heavy: bool = False
    fixtures: Mapping[str, App] = field(default_factory=dict)


@dataclass(frozen=True)
class Expect:
    statuses: tuple[int, ...] = ()
    authorized: bool = False

    def admits(self, status: int) -> bool:
        if self.authorized:
            return status not in (401, 403)
        return status in self.statuses

    def __str__(self) -> str:
        if self.authorized:
            return "authorized (not 401 or 403)"
        return "[" + " ".join(str(s) for s in self.statuses) + "]"


@dataclass
class Plan:
    """What a run does with one case: run steps, or skip for reason."""

    case: dict[str, Any]
    target: bool
    steps: list[dict[str, Any]] = field(default_factory=list)
    reason: str = ""
    gap: bool = False


def _expect(raw: Any, where: str) -> Expect:
    # A step the file reuses through a YAML anchor is the same object, read once already.
    if isinstance(raw, Expect):
        return raw
    if raw == "authorized":
        return Expect(authorized=True)
    if isinstance(raw, int) and not isinstance(raw, bool):
        return Expect(statuses=(raw,))
    if isinstance(raw, list) and all(isinstance(s, int) for s in raw):
        return Expect(statuses=tuple(raw))
    raise ValueError(
        f"{where}: expect must be a status, a list of statuses or authorized"
    )


def load(path: Path = CASES_PATH) -> list[dict[str, Any]]:
    """Reads and checks a case file, with each step's expect read into an Expect."""
    raw = yaml.safe_load(path.read_text())
    if raw.get("version") != 1:
        raise ValueError(f"cases: version {raw.get('version')}, want 1")
    seen: set[str] = set()
    cases = raw["cases"]
    for case in cases:
        case_id = case.get("id")
        if not case_id or case_id in seen:
            raise ValueError(f"cases: missing or repeated id {case_id!r}")
        seen.add(case_id)
        if case.get("since") not in STAGES:
            raise ValueError(f"{case_id}: since {case.get('since')!r} is not a stage")
        variants = (case.get("today") or []) + (case.get("target") or [])
        if not variants:
            raise ValueError(f"{case_id}: neither today nor target")
        for variant in variants:
            if not variant.get("modes"):
                raise ValueError(f"{case_id}: a variant names no mode")
            for mode in variant["modes"]:
                if mode not in MODES:
                    raise ValueError(f"{case_id}: mode {mode!r}")
            if not variant.get("skip") and not variant.get("steps"):
                raise ValueError(f"{case_id}: a variant has neither steps nor skip")
            for step in variant.get("steps") or []:
                where = f"{case_id}: step {step.get('method')} {step.get('path')}"
                if not step.get("method") or not str(step.get("path", "")).startswith(
                    "/"
                ):
                    raise ValueError(
                        f"{where}: a method and an absolute path are required"
                    )
                if step.get("transport") not in TRANSPORTS:
                    raise ValueError(f"{where}: transport {step.get('transport')!r}")
                kind = step.get("as", "")
                if kind not in CREDENTIALS and not kind.startswith(USER_KINDS):
                    raise ValueError(f"{where}: credential {kind!r}")
                step["expect"] = _expect(step.get("expect"), where)
    return cases


def env_from(environ: Mapping[str, str] | None = None) -> Env:
    """Reads Env, or raises NotConfigured saying why the run is not configured."""
    vars_ = os.environ if environ is None else environ

    def get(name: str) -> str:
        return vars_.get(name, "")

    url = get("AUTH_IT_URL").rstrip("/")
    if not url:
        raise NotConfigured(
            "AUTH_IT_URL is not set, so there is nothing to run the matrix against"
        )
    mode = get("AUTH_IT_MODE")
    if mode not in MODES:
        raise NotConfigured(f"AUTH_IT_MODE is {mode!r}: want proxy, api_key or noauth")
    stage = get("AUTH_IT_STAGE") or "T1"
    if stage not in STAGES:
        raise NotConfigured(f"AUTH_IT_STAGE is {stage!r}: want T1 to T5")
    place = get("AUTH_IT_ENV")
    if place not in ("", "local", "staging"):
        raise NotConfigured(f"AUTH_IT_ENV is {place!r}: want local or staging")
    signer = get("AUTH_IT_SIGNER") or (
        "unsigned" if mode == "noauth" else "stream-secret"
    )
    if signer == "es256-pem":
        raise NotConfigured(
            "AUTH_IT_SIGNER=es256-pem is for routers from T2 on; this runner signs HS256 until then"
        )
    app = App(
        key=get("AUTH_IT_API_KEY"),
        secret=get("AUTH_IT_SECRET") or get("AUTH_IT_PRIVATE_KEY"),
    )
    if not app.key:
        raise NotConfigured("AUTH_IT_API_KEY is not set (in noauth, the customer id)")
    if signer != "unsigned" and not app.secret:
        raise NotConfigured(f"AUTH_IT_SECRET is not set, and signer {signer} needs it")
    fixtures = {}
    for name in vars_:
        match = re.fullmatch(r"AUTH_IT_FIXTURE_(.+)_API_KEY", name)
        if match:
            fixtures[match.group(1).lower()] = App(
                key=get(name), secret=get(f"AUTH_IT_FIXTURE_{match.group(1)}_SECRET")
            )
    return Env(
        url=url,
        router_url=get("AUTH_IT_ROUTER_URL").rstrip("/"),
        mode=mode,
        stage=stage,
        where="S" if place == "staging" else "L",
        signer=signer,
        heavy=get("AUTH_IT_HEAVY") == "1",
        app=app,
        fixtures=fixtures,
    )


def missing(env: Env, needs: list[str], steps: list[dict[str, Any]]) -> str:
    """The first thing needs asks for that env does not have, or "". A step's app counts."""
    for need in list(needs) + [f"fixture:{s['app']}" for s in steps if s.get("app")]:
        if need == "gateway":
            if env.mode != "proxy":
                return "needs the gateway (AUTH_IT_MODE=proxy)"
        elif need == "router_direct":
            if not env.router_url:
                return (
                    "needs AUTH_IT_ROUTER_URL, the router with nothing in front of it"
                )
        elif need.startswith("fixture:"):
            name = need.removeprefix("fixture:")
            if name not in env.fixtures:
                return f"needs the fixture app {name} (AUTH_IT_FIXTURE_{name.upper()}_API_KEY)"
        elif need == "restart":
            return "needs the router restarted with other settings"
        elif need == "unit":
            return "covered by unit tests"
        else:
            return f"needs {need}, which this runner does not know"
    return ""


def select(cases: list[dict[str, Any]], env: Env) -> list[Plan]:
    """Decides, for every case, what a run in env does with it."""
    return [_select_case(case, env) for case in cases]


def _select_case(case: dict[str, Any], env: Env) -> Plan:
    plan = Plan(
        case=case,
        target=STAGES.index(env.stage) >= STAGES.index(case["since"]),
        gap=bool(case.get("gap")) and env.where == "S",
    )
    if env.where not in case.get("runs", []):
        plan.reason = (
            f"runs [{' '.join(case.get('runs', []))}], and this run is {env.where}"
        )
        return plan
    if case.get("heavy") and not env.heavy:
        plan.reason = "heavy: set AUTH_IT_HEAVY=1 to run it"
        return plan
    variants = (case.get("target") if plan.target else case.get("today")) or []
    which = f"target (since {case['since']})" if plan.target else "today"
    if not variants:
        plan.reason = f"no {which} expectation"
        return plan
    reasons = []
    for variant in variants:
        if env.mode not in variant["modes"]:
            continue
        if variant.get("skip"):
            reasons.append(variant["skip"])
            continue
        steps = variant.get("steps") or []
        lacking = missing(
            env, (case.get("needs") or []) + (variant.get("needs") or []), steps
        )
        if lacking:
            reasons.append(lacking)
            continue
        plan.steps.extend(steps)
    if not plan.steps:
        plan.reason = "; ".join(reasons or [f"{which} has nothing for mode {env.mode}"])
    return plan


_PLACEHOLDER = re.compile(r"\$\{([A-Za-z0-9_]+)\}")


def expand(text: str, captured: Mapping[str, str]) -> str:
    """Replaces ${name} with what an earlier step captured; a name nothing captured is an error."""

    def fill(match: re.Match[str]) -> str:
        name = match.group(1)
        if name not in captured:
            raise ValueError(f"${{{name}}} was not captured by an earlier step")
        return captured[name]

    return _PLACEHOLDER.sub(fill, text)


def _expand_any(value: Any, captured: Mapping[str, str]) -> Any:
    if isinstance(value, str):
        return expand(value, captured)
    if isinstance(value, list):
        return [_expand_any(inner, captured) for inner in value]
    if isinstance(value, dict):
        return {key: _expand_any(inner, captured) for key, inner in value.items()}
    return value


def _b64(raw: bytes) -> str:
    return base64.urlsafe_b64encode(raw).rstrip(b"=").decode()


def _encode(header: dict[str, Any], claims: dict[str, Any]) -> str:
    compact = json.dumps(header, separators=(",", ":")).encode()
    payload = json.dumps(claims, separators=(",", ":")).encode()
    return f"{_b64(compact)}.{_b64(payload)}"


def sign(secret: str, claims: dict[str, Any]) -> str:
    """An HS256 token for claims, valid for ten minutes unless claims say otherwise."""
    now = int(time.time())
    claims = {"iat": now - 5, "exp": now + 600, **claims}
    signing = _encode({"alg": "HS256", "typ": "JWT"}, claims)
    signature = hmac.new(secret.encode(), signing.encode(), hashlib.sha256).digest()
    return f"{signing}.{_b64(signature)}"


def _unsigned(claims: dict[str, Any]) -> str:
    return (
        _encode(
            {"alg": "none", "typ": "JWT"}, {**claims, "exp": int(time.time()) + 600}
        )
        + "."
    )


def token_for(kind: str, user: str, secret: str) -> str:
    """The token a credential kind presents; none presents none."""
    now = int(time.time())
    if kind in ("server", "server_for", "unknown_key"):
        return sign(secret, {"server": True})
    if kind == "user":
        return sign(secret, {"user_id": user})
    if kind == "guest":
        return sign(secret, {"user_id": user, "role": "guest"})
    if kind == "anonymous":
        return sign(secret, {})
    if kind == "bad_signature":
        return sign(WRONG_SECRET, {"server": True})
    if kind == "alg_none":
        return _unsigned({"server": True})
    if kind == "expired":
        return sign(secret, {"server": True, "iat": now - 7200, "exp": now - 3600})
    if kind == "token":
        return user
    if kind == "none":
        return ""
    raise ValueError(f"credential {kind!r}")


@dataclass
class Credential:
    """What a step presents: where it goes and how it is sent."""

    base: str
    headers: dict[str, str] = field(default_factory=dict)
    query: dict[str, str] = field(default_factory=dict)


def credential_for(
    env: Env, step: Mapping[str, Any], captured: Mapping[str, str]
) -> Credential:
    """What step presents in env's mode, with the tokens it needs signed."""
    app = env.fixtures.get(step["app"], App("", "")) if step.get("app") else env.app
    credential = Credential(base=env.url)
    kind, _, user = expand(step["as"], captured).partition(":")

    if kind == "forged_headers":
        # Around the gateway, writing what only the gateway may write.
        credential.base = env.router_url
        credential.headers["X-Stream-App-Id"] = FORGED_APP
        credential.headers["Stream-Auth-Type"] = "server"
        return credential

    if env.mode == "noauth":
        # The router asks only which customer: kinds come from T2's claims.
        credential.headers["X-Customer-Id"] = app.key
        token = token_for(kind, user, app.secret or WRONG_SECRET)
        if token and env.signer != "unsigned":
            credential.headers["Authorization"] = f"Bearer {token}"
        return credential

    key = UNKNOWN_KEY if kind == "unknown_key" else app.key
    auth_type = "jwt"
    if kind in ("server", "server_for", "expired"):
        auth_type = "server"
    if kind == "anonymous" and env.mode == "proxy":
        auth_type = "anonymous"
    if kind == "server_for":
        credential.headers["X-Stream-User-Id"] = user
    token = (
        ""
        if kind == "anonymous" and env.mode == "proxy"
        else token_for(kind, user, app.secret)
    )

    if env.mode == "api_key":
        credential.headers["X-Api-Key"] = key
        credential.headers["Stream-Auth-Type"] = auth_type
        if token:
            credential.headers["Authorization"] = f"Bearer {token}"
        # A socket carries no headers of its own in a browser: the query string says the same.
        credential.query["api_key"] = key
        if token:
            credential.query["token"] = token
    else:
        # Stream's own convention: the key in the query, the token bare. A backend says jwt.
        gateway_type = "jwt" if auth_type == "server" else auth_type
        credential.query["api_key"] = key
        credential.headers["stream-auth-type"] = gateway_type
        credential.query["stream-auth-type"] = gateway_type
        if token:
            credential.headers["Authorization"] = token
            credential.query["authorization"] = token
    return credential


def build_request(
    env: Env, step: Mapping[str, Any], captured: Mapping[str, str]
) -> tuple[str, str, dict[str, str], bytes | None]:
    """A step as (method, url, headers, body) in env, with the captured values filled in."""
    credential = credential_for(env, step, captured)
    if not credential.base:
        raise ValueError(f"no base URL for {step['as']}")
    parts = urlsplit(credential.base + expand(step["path"], captured))
    query = dict(parse_qsl(parts.query))
    headers = dict(credential.headers)
    body = None
    if step.get("body") is not None:
        body = json.dumps(_expand_any(step["body"], captured)).encode()
        headers["Content-Type"] = "application/json"
    scheme = parts.scheme
    if step.get("transport") == "ws":
        query.update(credential.query)
        scheme = scheme.replace("http", "ws", 1)
    elif env.mode == "proxy" and credential.query.get("api_key"):
        # The gateway reads the key from the query on every request.
        query["api_key"] = credential.query["api_key"]
    url = urlunsplit((scheme, parts.netloc, parts.path, urlencode(query), ""))
    return step["method"], url, headers, body


def _describe(fields: Any) -> str:
    """An error answer's code and message: the parts that say why, and never a token."""
    if not isinstance(fields, dict):
        return ""
    error = fields.get("error")
    inner: dict[str, Any] = error if isinstance(error, dict) else fields
    if "code" not in inner and "message" not in inner:
        return ""
    return f" ({inner.get('code')}: {inner.get('message')})"


def _field(fields: Any, name: str) -> str:
    value = fields.get(name) if isinstance(fields, dict) else None
    return "None" if value is None else str(value)


def _compare(
    step: Mapping[str, Any],
    status: int,
    headers: Mapping[str, str],
    fields: Any,
    captured: Mapping[str, str],
) -> str:
    expect: Expect = step["expect"]
    if not expect.admits(status):
        return f"answered {status}{_describe(fields)}, want {expect}"
    if step.get("header") and not headers.get(step["header"]):
        return f"answered {status} without {step['header']}"
    for name, captured_as in (step.get("same") or {}).items():
        if _field(fields, name) != captured.get(captured_as):
            return f"{name} changed, want the {captured_as} captured before"
    for name, captured_as in (step.get("differs") or {}).items():
        if _field(fields, name) == captured.get(captured_as):
            return f"{name} is still the {captured_as} captured before"
    for name, value in (step.get("differs_literal") or {}).items():
        if _field(fields, name) == value:
            return f"{name} is {value!r}, want any other"
    return ""


async def _send(
    session: aiohttp.ClientSession,
    step: Mapping[str, Any],
    method: str,
    url: str,
    headers: dict[str, str],
    body: bytes | None,
) -> tuple[int, Mapping[str, str], Any]:
    if step.get("transport") == "ws":
        try:
            socket = await session.ws_connect(url, headers=headers)
        except aiohttp.WSServerHandshakeError as refused:
            return refused.status, dict(refused.headers or {}), None
        await socket.close()
        return 101, {}, None
    async with session.request(method, url, headers=headers, data=body) as response:
        text = await response.text()
        try:
            fields = json.loads(text)
        except ValueError:
            fields = None
        return response.status, response.headers, fields


async def run(env: Env, steps: list[dict[str, Any]], timeout: float = 30.0) -> None:
    """Runs steps in order and raises AssertionError at the first that did not go as
    expected. A failure names the step, the status and the answer's code and message, never a
    token or a secret."""
    captured: dict[str, str] = {}
    async with aiohttp.ClientSession(
        timeout=aiohttp.ClientTimeout(total=timeout)
    ) as session:
        for index, step in enumerate(steps, start=1):
            times = max(step.get("repeat") or 1, 1)
            name = f"step {index} ({step['method']} {step['path']} as {step['as']}"
            for attempt in range(times):
                try:
                    method, url, headers, body = build_request(env, step, captured)
                    status, answer_headers, fields = await _send(
                        session, step, method, url, headers, body
                    )
                except (aiohttp.ClientError, ValueError, TimeoutError) as raised:
                    raise AssertionError(f"{name}): {raised}") from None
                problem = _compare(step, status, answer_headers, fields, captured)
                if problem:
                    of = f", attempt {attempt + 1} of {times}" if times > 1 else ""
                    raise AssertionError(f"{name}{of}): {problem}")
                for captured_as, field_name in (step.get("capture") or {}).items():
                    value = fields.get(field_name) if isinstance(fields, dict) else None
                    if not isinstance(value, str) or not value:
                        raise AssertionError(
                            f"{name}): no {field_name!r} to capture as {captured_as}"
                        )
                    captured[captured_as] = value
