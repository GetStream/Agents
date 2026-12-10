from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="PolicyDataPolicy")


@_attrs_define
class PolicyDataPolicy:
    """The data rules of an organization or an app for its requests. They apply to each routed request in addition to the
    rules of the request. The router routes a request only to a model whose declared data handling meets both.
    Otherwise, it refuses the request. The region comes from the region of the agent or from the data_policy.region of a
    direct call. These rules do not set the region. The object must not have region or other unknown fields.

        Attributes:
            allow_training (bool | Unset): If false, the router uses only providers that state that they do not train on the
                data. A provider with no published statement counts as a provider that trains on the data. By default, there is
                no training rule.
            retention (str | Unset): The maximum time that a provider can store the data: none, or a duration such as 30d or
                24h. By default, there is no retention rule. Example: none.
    """

    allow_training: bool | Unset = UNSET
    retention: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        allow_training = self.allow_training

        retention = self.retention

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if allow_training is not UNSET:
            field_dict["allow_training"] = allow_training
        if retention is not UNSET:
            field_dict["retention"] = retention

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        allow_training = d.pop("allow_training", UNSET)

        retention = d.pop("retention", UNSET)

        policy_data_policy = cls(
            allow_training=allow_training,
            retention=retention,
        )

        return policy_data_policy
