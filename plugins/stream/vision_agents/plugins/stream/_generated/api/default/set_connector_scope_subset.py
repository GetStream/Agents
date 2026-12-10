from http import HTTPStatus
from typing import Any
from urllib.parse import quote

import httpx

from ... import errors
from ...client import AuthenticatedClient, Client
from ...models.connector_scope_subset import ConnectorScopeSubset
from ...models.connector_scope_subset_request import ConnectorScopeSubsetRequest
from ...models.error_response import ErrorResponse
from ...types import Response


def _get_kwargs(
    id: str,
    *,
    body: ConnectorScopeSubsetRequest,
) -> dict[str, Any]:
    headers: dict[str, Any] = {}

    _kwargs: dict[str, Any] = {
        "method": "put",
        "url": "/v1/agents/connectors/{id}/scopes".format(
            id=quote(str(id), safe=""),
        ),
    }

    _kwargs["json"] = body.to_dict()

    headers["Content-Type"] = "application/json"

    _kwargs["headers"] = headers
    return _kwargs


def _parse_response(
    *, client: AuthenticatedClient | Client, response: httpx.Response
) -> ConnectorScopeSubset | ErrorResponse | None:
    if response.status_code == 200:
        response_200 = ConnectorScopeSubset.from_dict(response.json())

        return response_200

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
) -> Response[ConnectorScopeSubset | ErrorResponse]:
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
    body: ConnectorScopeSubsetRequest,
) -> Response[ConnectorScopeSubset | ErrorResponse]:
    """Ask a connector's users for fewer scopes

     Sets the scopes that every later consent of the app's connections to the connector asks for, instead
    of all the scopes the connector lists. Each connection is offered only the tools whose scopes are
    both in this list and in the connection's grant. A consent made before keeps its grant until the
    user connects again. Only a connector whose scopes_narrowable is true takes it.

    Server-side only: it needs a server-side token, so it cannot be reached from an end user's device.

    Args:
        id (str): The ID of the connector, such as slack.
        body (ConnectorScopeSubsetRequest): The scopes an app asks its users for at a connector,
            fewer than the connector lists.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ConnectorScopeSubset | ErrorResponse]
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
    body: ConnectorScopeSubsetRequest,
) -> ConnectorScopeSubset | ErrorResponse | None:
    """Ask a connector's users for fewer scopes

     Sets the scopes that every later consent of the app's connections to the connector asks for, instead
    of all the scopes the connector lists. Each connection is offered only the tools whose scopes are
    both in this list and in the connection's grant. A consent made before keeps its grant until the
    user connects again. Only a connector whose scopes_narrowable is true takes it.

    Server-side only: it needs a server-side token, so it cannot be reached from an end user's device.

    Args:
        id (str): The ID of the connector, such as slack.
        body (ConnectorScopeSubsetRequest): The scopes an app asks its users for at a connector,
            fewer than the connector lists.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ConnectorScopeSubset | ErrorResponse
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
    body: ConnectorScopeSubsetRequest,
) -> Response[ConnectorScopeSubset | ErrorResponse]:
    """Ask a connector's users for fewer scopes

     Sets the scopes that every later consent of the app's connections to the connector asks for, instead
    of all the scopes the connector lists. Each connection is offered only the tools whose scopes are
    both in this list and in the connection's grant. A consent made before keeps its grant until the
    user connects again. Only a connector whose scopes_narrowable is true takes it.

    Server-side only: it needs a server-side token, so it cannot be reached from an end user's device.

    Args:
        id (str): The ID of the connector, such as slack.
        body (ConnectorScopeSubsetRequest): The scopes an app asks its users for at a connector,
            fewer than the connector lists.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        Response[ConnectorScopeSubset | ErrorResponse]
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
    body: ConnectorScopeSubsetRequest,
) -> ConnectorScopeSubset | ErrorResponse | None:
    """Ask a connector's users for fewer scopes

     Sets the scopes that every later consent of the app's connections to the connector asks for, instead
    of all the scopes the connector lists. Each connection is offered only the tools whose scopes are
    both in this list and in the connection's grant. A consent made before keeps its grant until the
    user connects again. Only a connector whose scopes_narrowable is true takes it.

    Server-side only: it needs a server-side token, so it cannot be reached from an end user's device.

    Args:
        id (str): The ID of the connector, such as slack.
        body (ConnectorScopeSubsetRequest): The scopes an app asks its users for at a connector,
            fewer than the connector lists.

    Raises:
        errors.UnexpectedStatus: If the server returns an undocumented status code and Client.raise_on_unexpected_status is True.
        httpx.TimeoutException: If the request takes longer than Client.timeout.

    Returns:
        ConnectorScopeSubset | ErrorResponse
    """

    return (
        await asyncio_detailed(
            id=id,
            client=client,
            body=body,
        )
    ).parsed
