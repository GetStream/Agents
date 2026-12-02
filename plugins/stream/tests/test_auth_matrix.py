"""The auth matrix (sdks/testdata/auth/cases.yaml) against the deployment AUTH_IT_* names.

Marked live: without AUTH_IT_URL every case skips, so neither `pytest -m "not integration"`
nor a laptop with nothing running fails on it. Locally:
`localdev agents exec -org <name> -- uv run pytest -m live plugins/stream/tests`.
"""

import pytest

from .authit import NotConfigured, env_from, load, run, select

try:
    ENV = env_from()
    UNCONFIGURED = ""
except NotConfigured as reason:
    ENV = None
    UNCONFIGURED = str(reason)

PLANS = select(load(), ENV) if ENV else []


@pytest.mark.live
@pytest.mark.skipif(ENV is None, reason=UNCONFIGURED)
@pytest.mark.parametrize(
    "plan", PLANS or [None], ids=[p.case["id"] for p in PLANS] or ["unconfigured"]
)
async def test_auth_matrix_case(plan):
    assert ENV is not None and plan is not None
    if plan.reason:
        pytest.skip(plan.reason)
    try:
        await run(ENV, plan.steps)
    except AssertionError as failed:
        # A known gap is reported apart from pass and fail: skipped, with what happened.
        if plan.gap:
            pytest.skip(f"known gap (guests through the gateway): {failed}")
        raise AssertionError(f"{plan.case['title']}: {failed}") from None
    if plan.gap:
        pytest.skip(f"known gap now passes: take the gap marker off {plan.case['id']}")
