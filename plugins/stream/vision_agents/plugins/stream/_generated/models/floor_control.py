from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define

from ..types import UNSET, Unset

T = TypeVar("T", bound="FloorControl")


@_attrs_define
class FloorControl:
    """The model that controls the floor of an agent, and the maximum wait after the caller stops. With an empty object,
    the router uses its default rules. In an update, if you do not set it or set it to null, the stored value does not
    change. Any other value replaces the whole stored value.

        Attributes:
            max_wait_ms (int | Unset): The maximum wait of a caller for the answer after the caller stops, in milliseconds.
                The router selects the point of the model with the fewest cut-ins whose measured p90 wait is within this value.
                It must be at least the lowest p90 wait of the points. You cannot set it with the model flow-controller. By
                default, the server uses its default point. Example: 800.
            model (str | Unset): The model that controls the floor. It hears the audio of the caller, finds the end of a
                turn and handles speech over the agent. With flow-controller, the flow controller controls the floor, even if
                the router default is a model. If you set max_wait_ms, you must set model. If the router has no chorus-asr
                server, the router refuses stream/chorus-asr with a 400 not_configured. Example: stream/chorus-asr.
    """

    max_wait_ms: int | Unset = UNSET
    model: str | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        max_wait_ms = self.max_wait_ms

        model = self.model

        field_dict: dict[str, Any] = {}

        field_dict.update({})
        if max_wait_ms is not UNSET:
            field_dict["max_wait_ms"] = max_wait_ms
        if model is not UNSET:
            field_dict["model"] = model

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        max_wait_ms = d.pop("max_wait_ms", UNSET)

        model = d.pop("model", UNSET)

        floor_control = cls(
            max_wait_ms=max_wait_ms,
            model=model,
        )

        return floor_control
