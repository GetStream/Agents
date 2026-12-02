"""The Python runner of the auth matrix, offline: it reads the cases.yaml the Go reference
runner reads, selects what a run does with each case the same way, and builds the
credentials the router and the gateway read today. The live run is test_auth_matrix.py."""

import base64
import json
import time
from typing import Any

import pytest
from aiohttp import web
from aiohttp.test_utils import TestServer

from .authit import (
    App,
    Env,
    Expect,
    NotConfigured,
    credential_for,
    env_from,
    load,
    run,
    select,
)

CASES = load()


def _env(mode: str, stage: str = "T1", **overrides: Any) -> Env:
    values: dict[str, Any] = dict(
        url="http://router.invalid",
        mode=mode,
        stage=stage,
        where="L",
        signer="stream-secret",
        app=App("key-1", "secret-1"),
    )
    values.update(overrides)
    return Env(**values)


def _plan(case_id: str, env: Env):
    for plan in select(CASES, env):
        if plan.case["id"] == case_id:
            return plan
    raise AssertionError(f"no case {case_id}")


def _claims(token: str) -> dict[str, Any]:
    payload = token.removeprefix("Bearer ").split(".")[1]
    return json.loads(base64.urlsafe_b64decode(payload + "=" * (-len(payload) % 4)))


def _step(kind: str, expect: int = 200) -> dict[str, Any]:
    return {"as": kind, "method": "GET", "path": "/", "expect": Expect((expect,))}


class TestAuthMatrixRunner:
    def test_every_row_of_the_matrix_is_read(self):
        ids = [case["id"] for case in CASES]
        for case_id in (
            "M1",
            "M7",
            "K1",
            "K10",
            "G1",
            "G2b",
            "G2c",
            "G11",
            "P1",
            "P5",
            "X1",
            "X4b",
            "X8",
        ):
            assert case_id in ids
        assert len(set(ids)) == len(ids)

    def test_without_auth_it_url_the_run_is_not_configured_and_says_why(self):
        with pytest.raises(NotConfigured, match="AUTH_IT_URL is not set"):
            env_from({})
        with pytest.raises(NotConfigured, match="AUTH_IT_MODE"):
            env_from({"AUTH_IT_URL": "http://x", "AUTH_IT_MODE": "jwt"})
        with pytest.raises(NotConfigured, match="AUTH_IT_SECRET"):
            env_from(
                {
                    "AUTH_IT_URL": "http://x",
                    "AUTH_IT_MODE": "proxy",
                    "AUTH_IT_API_KEY": "k",
                }
            )

    def test_the_contract_its_defaults_and_its_fixtures_are_read(self):
        env = env_from(
            {
                "AUTH_IT_URL": "http://gateway/",
                "AUTH_IT_MODE": "proxy",
                "AUTH_IT_API_KEY": "k",
                "AUTH_IT_SECRET": "s",
                "AUTH_IT_FIXTURE_SUSPENDED_API_KEY": "ks",
                "AUTH_IT_FIXTURE_SUSPENDED_SECRET": "ss",
            }
        )
        assert (env.url, env.stage, env.where, env.signer) == (
            "http://gateway",
            "T1",
            "L",
            "stream-secret",
        )
        assert env.fixtures["suspended"] == App("ks", "ss")
        assert "ss" not in repr(env), "a secret is never printed"
        noauth = env_from(
            {
                "AUTH_IT_URL": "http://r",
                "AUTH_IT_MODE": "noauth",
                "AUTH_IT_API_KEY": "c",
            }
        )
        assert noauth.signer == "unsigned"

    def test_today_comes_before_a_cases_stage_and_its_target_from_it_on(self):
        case = next(
            c
            for c in CASES
            if c["since"] != "T1" and c.get("today") and c.get("target")
        )
        assert not _plan(case["id"], _env("proxy", "T1")).target
        assert _plan(case["id"], _env("proxy", case["since"])).target

    def test_what_a_run_cannot_do_is_skipped_with_the_reason(self):
        for plan in select(CASES, _env("proxy")):
            assert plan.steps or plan.reason, (
                f"{plan.case['id']} neither runs nor says why not"
            )
        heavy = next((c for c in CASES if c.get("heavy")), None)
        if heavy:
            assert "heavy" in _plan(heavy["id"], _env("proxy")).reason

    def test_a_backend_through_the_gateway_is_an_app_signed_token_naming_nobody(self):
        proxied = credential_for(_env("proxy"), _step("server"), {})
        assert proxied.headers["stream-auth-type"] == "jwt"
        assert proxied.query["api_key"] == "key-1"
        assert sorted(_claims(proxied.headers["Authorization"])) == [
            "exp",
            "iat",
            "server",
        ]

        keyed = credential_for(_env("api_key"), _step("server"), {})
        assert keyed.headers["Stream-Auth-Type"] == "server"
        assert keyed.headers["Authorization"].startswith("Bearer ")

        noauth = credential_for(_env("noauth", signer="unsigned"), _step("server"), {})
        assert noauth.headers == {"X-Customer-Id": "key-1"}

    def test_guest_expired_and_unsigned_tokens_are_signed_as_the_rows_ask(self):
        def at(kind: str):
            return credential_for(_env("api_key"), _step(kind, 401), {})

        guest = _claims(at("guest:g-1").headers["Authorization"])
        assert (guest["user_id"], guest["role"]) == ("g-1", "guest")
        assert _claims(at("expired").headers["Authorization"])["exp"] < time.time()
        assert at("alg_none").headers["Authorization"].endswith(".")
        assert at("unknown_key").headers["X-Api-Key"] == "authit-unknown-key"

    async def test_steps_run_in_order_carrying_what_one_captured_into_the_next(self):
        seen: list[str] = []

        async def handle(request: web.Request) -> web.Response:
            seen.append(f"{request.method} {request.path}")
            if request.path == "/sessions/s-1":
                return web.json_response({"id": "s-1"})
            if request.path == "/sessions":
                return web.json_response({"id": "s-1"}, status=201)
            return web.json_response(
                {"error": {"code": "unauthenticated", "message": "no"}}, status=401
            )

        app = web.Application()
        app.router.add_route("*", "/{tail:.*}", handle)
        async with TestServer(app) as server:
            url = str(server.make_url("")).rstrip("/")
            expect = Expect
            steps = [
                {
                    "as": "server",
                    "method": "POST",
                    "path": "/sessions",
                    "body": {},
                    "expect": expect((200, 201)),
                    "capture": {"session": "id"},
                },
                {
                    "as": "server",
                    "method": "GET",
                    "path": "/sessions/${session}",
                    "expect": expect((200,)),
                    "same": {"id": "session"},
                },
            ]
            await run(_env("proxy", url=url), steps)
            assert seen == ["POST /sessions", "GET /sessions/s-1"]

            with pytest.raises(AssertionError) as failed:
                await run(
                    _env("proxy", url=url),
                    [
                        {
                            "as": "none",
                            "method": "GET",
                            "path": "/configs",
                            "expect": expect((200,)),
                        }
                    ],
                )
            assert "answered 401 (unauthenticated: no)" in str(failed.value)
            assert "secret-1" not in str(failed.value)
