import base64
import json
from urllib.parse import parse_qs, urlsplit

import pytest
from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric.ed25519 import (
    Ed25519PrivateKey,
    Ed25519PublicKey,
)

from vision_agents.plugins.stream._backend import Backend


@pytest.fixture
def ed25519_pair() -> tuple[Ed25519PublicKey, str]:
    private_key = Ed25519PrivateKey.generate()
    pem = private_key.private_bytes(
        encoding=serialization.Encoding.PEM,
        format=serialization.PrivateFormat.PKCS8,
        encryption_algorithm=serialization.NoEncryption(),
    ).decode()
    return private_key.public_key(), pem


def _verify_bearer(auth_header: str, public_key: Ed25519PublicKey) -> dict[str, object]:
    assert auth_header.startswith("Bearer ")
    token = auth_header.removeprefix("Bearer ")
    raw_header, raw_payload, raw_sig = token.split(".")
    header = json.loads(base64.urlsafe_b64decode(raw_header + "=="))
    assert header["alg"] == "EdDSA"
    sig = base64.urlsafe_b64decode(raw_sig + "==")
    public_key.verify(sig, f"{raw_header}.{raw_payload}".encode())
    return json.loads(base64.urlsafe_b64decode(raw_payload + "=="))


class TestBackendEd25519:
    def test_invalid_private_key_is_refused(self) -> None:
        with pytest.raises(ValueError):
            Backend(url="http://localhost:8080", private_key="not-a-key")

    def test_server_credentials_sign_eddsa_bearer(
        self, ed25519_pair: tuple[Ed25519PublicKey, str]
    ) -> None:
        public_key, private_key_pem = ed25519_pair
        backend = Backend(
            url="http://localhost:8080",
            api_key="pub-key",
            customer_id="org-1",
            app_id="app-1",
            private_key=private_key_pem,
            team="sales",
            usage_categories=["support"],
        )

        assert backend.server_side is True
        headers = backend.headers
        assert "X-Api-Key" not in headers
        assert "api_key" not in headers

        claims = _verify_bearer(headers["Authorization"], public_key)
        assert claims["customer_id"] == "org-1"
        assert claims["app_id"] == "app-1"
        assert claims["kind"] == "server"
        assert claims["team"] == "sales"
        assert claims["usage_categories"] == ["support"]

    def test_client_credentials_and_socket_api_key(
        self, ed25519_pair: tuple[Ed25519PublicKey, str]
    ) -> None:
        public_key, private_key_pem = ed25519_pair
        backend = Backend(
            url="https://router.example.com",
            api_key="pub-key",
            customer_id="org-1",
            app_id="app-1",
            user_id="user-42",
            private_key=private_key_pem,
        )

        claims = _verify_bearer(backend.headers["Authorization"], public_key)
        assert claims["kind"] == "authenticated"
        assert claims["user_id"] == "user-42"

        ws = urlsplit(backend.socket("/v1/dispatch?capacity=4"))
        assert ws.scheme == "wss"
        params = parse_qs(ws.query)
        assert params["api_key"] == ["pub-key"]
        assert params["capacity"] == ["4"]
