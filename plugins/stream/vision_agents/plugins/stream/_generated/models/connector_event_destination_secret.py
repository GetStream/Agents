from __future__ import annotations

from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, Self, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

if TYPE_CHECKING:
    from ..models.connector_event_destination import ConnectorEventDestination


T = TypeVar("T", bound="ConnectorEventDestinationSecret")


@_attrs_define
class ConnectorEventDestinationSecret:
    """An event destination and its signing secret.

    Attributes:
        destination (ConnectorEventDestination): A URL of your app that gets the raw provider events of a connector, for
            example the Slack events block_actions or reaction_added. The router sends each event as a POST with the body,
            the Content-Type and the signature and timestamp headers of the provider. The router also signs each event with
            the secret of the destination, in the Standard Webhooks format (webhook-id, webhook-timestamp, webhook-
            signature). After a 2xx response, the router does not send the event again. After a 5xx, a 429 or no response,
            the router sends the event again after 5 s, 5 min, 30 min and 2 h. After other responses, the router does not
            send the event again. The signature headers of the provider are present only while the check of the provider
            accepts them: for Slack, until X-Slack-Request-Timestamp is 5 minutes old. A later send, for example a retry
            after 5 min, has only the Content-Type header of the provider: verify it with webhook-signature. The webhook-id
            is the same for all sends of one provider event. The router makes it from the event ID of the provider. For
            Slack, it is event_id, or trigger_id for an interaction. If the event has no ID, the router makes it from the
            body.
        secret (str): The Standard Webhooks signing secret: whsec_ and 32 random bytes in base64. Store it: no other
            response contains it.
    """

    destination: ConnectorEventDestination
    secret: str
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        destination = self.destination.to_dict()

        secret = self.secret

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "destination": destination,
                "secret": secret,
            }
        )

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.connector_event_destination import ConnectorEventDestination

        d = dict(src_dict)
        destination = ConnectorEventDestination.from_dict(d.pop("destination"))

        secret = d.pop("secret")

        connector_event_destination_secret = cls(
            destination=destination,
            secret=secret,
        )

        connector_event_destination_secret.additional_properties = d
        return connector_event_destination_secret

    @property
    def additional_keys(self) -> list[str]:
        return list(self.additional_properties.keys())

    def __getitem__(self, key: str) -> Any:
        return self.additional_properties[key]

    def __setitem__(self, key: str, value: Any) -> None:
        self.additional_properties[key] = value

    def __delitem__(self, key: str) -> None:
        del self.additional_properties[key]

    def __contains__(self, key: str) -> bool:
        return key in self.additional_properties
