from __future__ import annotations

import datetime
from collections.abc import Mapping
from typing import TYPE_CHECKING, Any, TypeVar

from attrs import define as _attrs_define
from typing_extensions import Self

from ..types import UNSET, Unset

if TYPE_CHECKING:
    from ..models.price_entry_input import PriceEntryInput


T = TypeVar("T", bound="PriceChangeInput")


@_attrs_define
class PriceChangeInput:
    """
    Attributes:
        name (str): 1 to 48 characters of a-z, 0-9 and _. The change is named with the UTC time it was made before it.
        reason (str): What changed, from what to what. At least one sentence; trimmed, and refused when blank.
        source (str): The vendor's page and the date it was read, or the operator's own decision. Trimmed, and refused
            when blank.
        entries (list[PriceEntryInput]): Each replaces its item's entry under its when whole: its cost, its price and
            every tier of both.
        confirm (bool | Unset): Required when the preview answers confirmation_required.
        effective_at (datetime.datetime | Unset): When the change takes effect. Absent is now; it may be up to two years
            ahead, but never more than 5 minutes in the past, and a time up to 5 minutes past is taken as now.
    """

    name: str
    reason: str
    source: str
    entries: list[PriceEntryInput]
    confirm: bool | Unset = UNSET
    effective_at: datetime.datetime | Unset = UNSET

    def to_dict(self) -> dict[str, Any]:
        name = self.name

        reason = self.reason

        source = self.source

        entries = []
        for entries_item_data in self.entries:
            entries_item = entries_item_data.to_dict()
            entries.append(entries_item)

        confirm = self.confirm

        effective_at: str | Unset = UNSET
        if not isinstance(self.effective_at, Unset):
            effective_at = self.effective_at.isoformat()

        field_dict: dict[str, Any] = {}

        field_dict.update(
            {
                "name": name,
                "reason": reason,
                "source": source,
                "entries": entries,
            }
        )
        if confirm is not UNSET:
            field_dict["confirm"] = confirm
        if effective_at is not UNSET:
            field_dict["effective_at"] = effective_at

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        from ..models.price_entry_input import PriceEntryInput

        d = dict(src_dict)
        name = d.pop("name")

        reason = d.pop("reason")

        source = d.pop("source")

        entries = []
        _entries = d.pop("entries")
        for entries_item_data in _entries:
            entries_item = PriceEntryInput.from_dict(entries_item_data)

            entries.append(entries_item)

        confirm = d.pop("confirm", UNSET)

        _effective_at = d.pop("effective_at", UNSET)
        effective_at: datetime.datetime | Unset
        if isinstance(_effective_at, Unset):
            effective_at = UNSET
        else:
            effective_at = datetime.datetime.fromisoformat(_effective_at)

        price_change_input = cls(
            name=name,
            reason=reason,
            source=source,
            entries=entries,
            confirm=confirm,
            effective_at=effective_at,
        )

        return price_change_input
