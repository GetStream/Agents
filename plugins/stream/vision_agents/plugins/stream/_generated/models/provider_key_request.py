from __future__ import annotations

from collections.abc import Mapping
from typing import Any, Self, TypeVar

from attrs import define as _attrs_define
from attrs import field as _attrs_field

from ..types import UNSET, Unset

T = TypeVar("T", bound="ProviderKeyRequest")


@_attrs_define
class ProviderKeyRequest:
    """
    Attributes:
        api_key (str): The key from the vendor. The router stores it encrypted and never returns it.
        provider (str): The vendor of the key: a language model vendor whose models take a key of the customer on this
            deployment (openai, anthropic, gemini, xai, deepseek if routed), turbopuffer or daytona. Example: anthropic.
        region (str | Unset): The region of the work for this key. The router tries only the instances in this region
            with the key. Defaults to us. Example: eu.
    """

    api_key: str
    provider: str
    region: str | Unset = UNSET
    additional_properties: dict[str, Any] = _attrs_field(init=False, factory=dict)

    def to_dict(self) -> dict[str, Any]:
        api_key = self.api_key

        provider = self.provider

        region = self.region

        field_dict: dict[str, Any] = {}
        field_dict.update(self.additional_properties)
        field_dict.update(
            {
                "api_key": api_key,
                "provider": provider,
            }
        )
        if region is not UNSET:
            field_dict["region"] = region

        return field_dict

    @classmethod
    def from_dict(cls, src_dict: Mapping[str, Any]) -> Self:
        d = dict(src_dict)
        api_key = d.pop("api_key")

        provider = d.pop("provider")

        region = d.pop("region", UNSET)

        provider_key_request = cls(
            api_key=api_key,
            provider=provider,
            region=region,
        )

        provider_key_request.additional_properties = d
        return provider_key_request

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
