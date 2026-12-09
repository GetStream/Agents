from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="SessionForkPoint")


@_attrs_define
class SessionForkPoint:
    """Where the history that a fork carried from its parent stops.

    Attributes:
        messages (bool): If true, the fork carried its parent's history. If false, it carried none.
        response_id (str | Unset): The parent's response that the carried history ends with. If it is absent and
            messages is true, the history is the parent's conversation as it was at the fork's created_at.
    """

    messages: bool
    response_id: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        messages = self.messages

        response_id = self.response_id

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "messages": messages,
            }
        )
        if response_id is not UNSET:
            field_dict["response_id"] = response_id

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        messages = d.pop("messages")

        response_id = d.pop("response_id", UNSET)

        session_fork_point = cls(
            messages=messages,
            response_id=response_id,
        )

        session_fork_point.additional_properties = d
        return session_fork_point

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
