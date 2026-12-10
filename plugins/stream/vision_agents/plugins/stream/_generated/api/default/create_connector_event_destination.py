from http import HTTPStatus
from typing import Any
from urllib.parse import quote

import httpx

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.connector_event_destination_request import (
    ConnectorEventDestinationRequest,
)
from ...models.connector_event_destination_secret import ConnectorEventDestinationSecret
from ...models.error_response import ErrorResponse
from ...types import Response


def _get_kwargs(
    id: str,
    *,
    body: ConnectorEventDestinationRequest,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    _kwargs: dict[str, Any] = {
        "method": "post",
        "url": "/v1/agents/connectors/{id}/event-destinations".format(
            id=quote(str(id), safe=""),
        ),
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> ConnectorEventDestinationSecret | ErrorResponse | None:
    if response.status_code == 201:
        response_201 = ConnectorEventDestinationSecret.from_dict(response.json())

        return response_201

    if response.status_code == 400:
        response_400 = ErrorResponse.from_dict(response.json())

        return response_400

    if response.status_code == 401:
        response_401 = ErrorResponse.from_dict(response.json())

        return response_401

    if response.status_code == 402:
        response_402 = ErrorResponse.from_dict(response.json())

        return response_402

    if response.status_code == 403:
        response_403 = ErrorResponse.from_dict(response.json())

        return response_403

    if response.status_code == 404:
        response_404 = ErrorResponse.from_dict(response.json())

        return response_404

    if response.status_code == 409:
        response_409 = ErrorResponse.from_dict(response.json())

        return response_409

    if response.status_code == 500:
        response_500 = ErrorResponse.from_dict(response.json())

        return response_500

    if response.status_code == 503:
        response_503 = ErrorResponse.from_dict(response.json())

        return response_503

    if client.raise_on_unexpected_status:
        raise errors.UnexpectedStatus(response.status_code, response.content)
    else:
        return None


def _build_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> Response[ConnectorEventDestinationSecret | ErrorResponse]:
    return Response(
        status_code=HTTPStatus(response.status_code),
        content=response.content,
        headers=response.headers,
        parsed=_parse_response(client=client, response=response),
    )


def sync_detailed(
    id: str,
    *,
    client: AuthenticatedClient | Client,
    body: ConnectorEventDestinationRequest,
) -> Response[ConnectorEventDestinationSecret | ErrorResponse]:
    """Create an event destination

     Creates an event destination: a URL that gets the raw provider events of the connector. The router
    forwards only the events of a provider app of your app, for example your Slack app. A connector can
    have 3 event destinations or fewer. The response contains the signing secret of the destination. No
    other response contains it.

    With the connector ID `stream`, the destination gets the events of the router. These events need no
    provider app. The router sends `account.balance_low` when the balance of the organization is at or
    below its warning threshold. It sends `account.balance_exhausted` when the balance is 0 or lower.
    The router sends each event once for each crossing, to all `stream` destinations of all apps of the
    organization. The forward value of the destination has no effect on these events. The balance
    includes only finished work, so it can be higher than X-Stream-Balance-Micros. After a change to the
    credit of the organization (a top-up, a grant, a refund or an adjustment), the router can send the
    events again. The body is `{type, timestamp, data: {organization_id, app_id, balance_micros,
    threshold_micros, tier}}`. The webhook-id is `balance:<organization>:<kind>:<granted_micros>`.

    A client device cannot call it.

    Args:
        id (str): The ID of the connector, for example slack_bot. Use stream to select the events
            of the router.
        body (ConnectorEventDestinationRequest): An event destination to create. The router
            refuses an unknown field.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ConnectorEventDestinationSecret | ErrorResponse]
    """

    kwargs = _get_kwargs(
        id=id,
        body=body,
    )

    response = client.get_httpx_client().request(
        **kwargs,
    )

    return _build_response(client=client, response=response)


def sync(
    id: str,
    *,
    client: AuthenticatedClient | Client,
    body: ConnectorEventDestinationRequest,
) -> ConnectorEventDestinationSecret | ErrorResponse | None:
    """Create an event destination

     Creates an event destination: a URL that gets the raw provider events of the connector. The router
    forwards only the events of a provider app of your app, for example your Slack app. A connector can
    have 3 event destinations or fewer. The response contains the signing secret of the destination. No
    other response contains it.

    With the connector ID `stream`, the destination gets the events of the router. These events need no
    provider app. The router sends `account.balance_low` when the balance of the organization is at or
    below its warning threshold. It sends `account.balance_exhausted` when the balance is 0 or lower.
    The router sends each event once for each crossing, to all `stream` destinations of all apps of the
    organization. The forward value of the destination has no effect on these events. The balance
    includes only finished work, so it can be higher than X-Stream-Balance-Micros. After a change to the
    credit of the organization (a top-up, a grant, a refund or an adjustment), the router can send the
    events again. The body is `{type, timestamp, data: {organization_id, app_id, balance_micros,
    threshold_micros, tier}}`. The webhook-id is `balance:<organization>:<kind>:<granted_micros>`.

    A client device cannot call it.

    Args:
        id (str): The ID of the connector, for example slack_bot. Use stream to select the events
            of the router.
        body (ConnectorEventDestinationRequest): An event destination to create. The router
            refuses an unknown field.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ConnectorEventDestinationSecret | ErrorResponse
    """

    return sync_detailed(
        id=id,
        client=client,
        body=body,
    ).parsed


async def asyncio_detailed(
    id: str,
    *,
    client: AuthenticatedClient | Client,
    body: ConnectorEventDestinationRequest,
) -> Response[ConnectorEventDestinationSecret | ErrorResponse]:
    """Create an event destination

     Creates an event destination: a URL that gets the raw provider events of the connector. The router
    forwards only the events of a provider app of your app, for example your Slack app. A connector can
    have 3 event destinations or fewer. The response contains the signing secret of the destination. No
    other response contains it.

    With the connector ID `stream`, the destination gets the events of the router. These events need no
    provider app. The router sends `account.balance_low` when the balance of the organization is at or
    below its warning threshold. It sends `account.balance_exhausted` when the balance is 0 or lower.
    The router sends each event once for each crossing, to all `stream` destinations of all apps of the
    organization. The forward value of the destination has no effect on these events. The balance
    includes only finished work, so it can be higher than X-Stream-Balance-Micros. After a change to the
    credit of the organization (a top-up, a grant, a refund or an adjustment), the router can send the
    events again. The body is `{type, timestamp, data: {organization_id, app_id, balance_micros,
    threshold_micros, tier}}`. The webhook-id is `balance:<organization>:<kind>:<granted_micros>`.

    A client device cannot call it.

    Args:
        id (str): The ID of the connector, for example slack_bot. Use stream to select the events
            of the router.
        body (ConnectorEventDestinationRequest): An event destination to create. The router
            refuses an unknown field.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ConnectorEventDestinationSecret | ErrorResponse]
    """

    kwargs = _get_kwargs(
        id=id,
        body=body,
    )

    response = await client.get_async_httpx_client().request(**kwargs)

    return _build_response(client=client, response=response)


async def asyncio(
    id: str,
    *,
    client: AuthenticatedClient | Client,
    body: ConnectorEventDestinationRequest,
) -> ConnectorEventDestinationSecret | ErrorResponse | None:
    """Create an event destination

     Creates an event destination: a URL that gets the raw provider events of the connector. The router
    forwards only the events of a provider app of your app, for example your Slack app. A connector can
    have 3 event destinations or fewer. The response contains the signing secret of the destination. No
    other response contains it.

    With the connector ID `stream`, the destination gets the events of the router. These events need no
    provider app. The router sends `account.balance_low` when the balance of the organization is at or
    below its warning threshold. It sends `account.balance_exhausted` when the balance is 0 or lower.
    The router sends each event once for each crossing, to all `stream` destinations of all apps of the
    organization. The forward value of the destination has no effect on these events. The balance
    includes only finished work, so it can be higher than X-Stream-Balance-Micros. After a change to the
    credit of the organization (a top-up, a grant, a refund or an adjustment), the router can send the
    events again. The body is `{type, timestamp, data: {organization_id, app_id, balance_micros,
    threshold_micros, tier}}`. The webhook-id is `balance:<organization>:<kind>:<granted_micros>`.

    A client device cannot call it.

    Args:
        id (str): The ID of the connector, for example slack_bot. Use stream to select the events
            of the router.
        body (ConnectorEventDestinationRequest): An event destination to create. The router
            refuses an unknown field.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ConnectorEventDestinationSecret | ErrorResponse
    """

    return (
        await asyncio_detailed(
            id=id,
            client=client,
            body=body,
        )
    ).parsed
