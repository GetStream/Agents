from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..models.connector_event_forward import ConnectorEventForward
from ..types import UNSET, Unset

T = TypeVar("T", bound="ConnectorEventDestination")


@_attrs_define
class ConnectorEventDestination:
    """A URL of your app that gets the raw provider events of a connector, for example the Slack events block_actions or
    reaction_added. The router sends each event as a POST with the body, the Content-Type and the signature and
    timestamp headers of the provider. The router also signs each event with the secret of the destination, in the
    Standard Webhooks format (webhook-id, webhook-timestamp, webhook-signature). After a 2xx response, the router does
    not send the event again. After a 5xx, a 429 or no response, the router sends the event again after 5 s, 5 min, 30
    min and 2 h. After other responses, the router does not send the event again. The signature headers of the provider
    are present only while the check of the provider accepts them: for Slack, until X-Slack-Request-Timestamp is 5
    minutes old. A later send, for example a retry after 5 min, has only the Content-Type header of the provider: verify
    it with webhook-signature. The webhook-id is the same for all sends of one provider event. The router makes it from
    the event ID of the provider. For Slack, it is event_id, or trigger_id for an interaction. If the event has no ID,
    the router makes it from the body.

        Attributes:
            connector_id (str):
            created_at (datetime.datetime):
            forward (ConnectorEventForward): The deliveries that the destination gets. With unhandled, the destination gets
                the deliveries that the router does not act on, for example a Slack button click, a reaction, a modal submission
                or a message that no agent of the app answers. Use it if your own code runs next to the agent of the router.
                With all, the destination gets all verified deliveries, including messages and grant events. It gets no URL
                handshake of the provider. Use it if your app runs its own agent. With each value, an agent of the app answers
                its messages. A Slack reply that does not mention the bot, in a thread that the agent is not in yet, is
                unhandled when it arrives. If the mention that starts the thread arrives in the next 10 minutes, for example a
                Slack retry of the mention, the agent also answers the reply. The router does not take back the forward. The
                router sends no event to report that the agent answered the reply.
            id (str):
            updated_at (datetime.datetime): When the secret was last rotated. Before the first rotation, it is the creation
                time.
            url (str):
            previous_secret_until (datetime.datetime | Unset): The end of the period in which the router also signs with the
                previous secret after a rotation. It is absent if the router signs only with the current secret.
    """

    connector_id: str
    created_at: datetime.datetime
    forward: ConnectorEventForward
    id: str
    updated_at: datetime.datetime
    url: str
    previous_secret_until: datetime.datetime | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        connector_id = self.connector_id

        created_at = self.created_at.isoformat()

        forward = self.forward.value

        id = self.id

        updated_at = self.updated_at.isoformat()

        url = self.url

        previous_secret_until: str | Unset = UNSET
        if not isinstance(self.previous_secret_until, Unset):
            previous_secret_until = self.previous_secret_until.isoformat()

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "connector_id": connector_id,
                "created_at": created_at,
                "forward": forward,
                "id": id,
                "updated_at": updated_at,
                "url": url,
            }
        )
        if previous_secret_until is not UNSET:
            field_dict["previous_secret_until"] = previous_secret_until

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        connector_id = d.pop("connector_id")

        created_at = datetime.datetime.fromisoformat(d.pop("created_at"))

        forward = ConnectorEventForward._decode(d.pop("forward"))

        id = d.pop("id")

        updated_at = datetime.datetime.fromisoformat(d.pop("updated_at"))

        url = d.pop("url")

        _previous_secret_until = d.pop("previous_secret_until", UNSET)
        previous_secret_until: datetime.datetime | Unset
        if isinstance(_previous_secret_until, Unset):
            previous_secret_until = UNSET
        else:
            previous_secret_until = datetime.datetime.fromisoformat(
                _previous_secret_until
            )

        connector_event_destination = cls(
            connector_id=connector_id,
            created_at=created_at,
            forward=forward,
            id=id,
            updated_at=updated_at,
            url=url,
            previous_secret_until=previous_secret_until,
        )

        connector_event_destination.additional_properties = d
        return connector_event_destination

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
