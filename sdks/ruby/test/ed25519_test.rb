# frozen_string_literal: true

require "base64"
require "json"
require "minitest/autorun"
require "openssl"
require "uri"
require_relative "../lib/getstream/vision_agents"

class Ed25519BackendTest < Minitest::Test
  def setup
    @key = OpenSSL::PKey.generate_key("ED25519")
    @pem = @key.private_to_pem
  end

  def verify_bearer(auth_header)
    assert auth_header&.start_with?("Bearer "), "expected Bearer header"
    raw_header, raw_payload, raw_sig = auth_header.delete_prefix("Bearer ").split(".")
    header = JSON.parse(Base64.urlsafe_decode64(raw_header))
    assert_equal "EdDSA", header["alg"]
    assert @key.verify(nil, Base64.urlsafe_decode64(raw_sig), "#{raw_header}.#{raw_payload}")
    JSON.parse(Base64.urlsafe_decode64(raw_payload))
  end

  def test_invalid_private_key_is_refused
    assert_raises(GetStream::VisionAgents::ConfigurationError) do
      GetStream::VisionAgents::Backend.new(url: "http://localhost:8080", private_key: "not-a-key")
    end
  end

  def test_server_and_client_credentials_and_socket_url
    backend = GetStream::VisionAgents::Backend.new(
      url: "https://router.example.com",
      api_key: "pub-key",
      customer_id: "org-1",
      app_id: "app-1",
      private_key: @pem,
      team: "sales",
      usage_categories: ["support"]
    )

    assert backend.server_side?
    headers = backend.headers
    refute headers.key?("X-Api-Key")
    refute headers.key?("api_key")

    claims = verify_bearer(headers["Authorization"])
    assert_equal "org-1", claims["customer_id"]
    assert_equal "app-1", claims["app_id"]
    assert_equal "server", claims["kind"]
    assert_equal "sales", claims["team"]
    assert_equal ["support"], claims["usage_categories"]

    ws = URI(backend.socket_url("/v1/dispatch?capacity=4"))
    params = URI.decode_www_form(ws.query).to_h
    assert_equal "wss", ws.scheme
    assert_equal "pub-key", params["api_key"]
    assert_equal "4", params["capacity"]
  end
end
