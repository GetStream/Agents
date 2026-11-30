package auth

import (
	"context"
	"crypto"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

// JWTClaims is the payload the auth gateway signs and forwards to the router.
//
// SDKs omit customer_id and app_id unless running locally without a gateway; in
// production the gateway looks them up from api_key, verifies the caller's token,
// and re-signs the JWT with both claims set.
type JWTClaims struct {
	jwt.RegisteredClaims
	CustomerID string `json:"customer_id,omitempty"`
	AppID      string `json:"app_id,omitempty"`
	UserID     string `json:"user_id,omitempty"`
	AuthType   string `json:"auth_type,omitempty"`
}

// NewJWT builds an authenticator that verifies gateway-signed EdDSA (Ed25519)
// JWTs using the gateway's PEM-encoded public key.
func NewJWT(publicKeyPEM string) (Authenticator, error) {
	trimmed := strings.TrimSpace(publicKeyPEM)
	if trimmed == "" {
		return nil, errors.New("auth: jwt public key is required")
	}
	key, err := jwt.ParseEdPublicKeyFromPEM([]byte(trimmed))
	if err != nil {
		return nil, fmt.Errorf("auth: parse jwt Ed25519 public key: %w", err)
	}
	return jwtAuth{publicKey: key}, nil
}

type jwtAuth struct {
	publicKey crypto.PublicKey
}

func (j jwtAuth) Authenticate(_ context.Context, r *http.Request) (Principal, error) {
	raw := jwtToken(r)
	if raw == "" {
		return Principal{}, ErrUnauthenticated
	}

	var claims JWTClaims
	_, err := jwt.ParseWithClaims(raw, &claims,
		func(*jwt.Token) (any, error) { return j.publicKey, nil },
		// Pin EdDSA so a token cannot downgrade to "none" or confuse the public key as an HMAC secret.
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}

	customerID := strings.TrimSpace(claims.CustomerID)
	appID := strings.TrimSpace(claims.AppID)
	if customerID == "" || appID == "" {
		return Principal{}, ErrUnauthenticated
	}

	userID := strings.TrimSpace(claims.UserID)
	serverSide := strings.EqualFold(strings.TrimSpace(claims.AuthType), AuthTypeServer)

	kind := KindAuthenticated
	switch {
	case serverSide:
		kind = KindServer
	case userID == "":
		kind = KindAnonymous
	}

	return Principal{
		OrganizationID: customerID,
		AppID:          appID,
		UserID:         userID,
		Kind:           kind,
		ServerSide:     serverSide,
		APIKey:         strings.TrimSpace(r.URL.Query().Get(APIKeyParam)),
	}, nil
}

// jwtToken extracts the bearer token from Authorization for HTTP requests or
// from Sec-WebSocket-Protocol for WebSocket upgrades.
func jwtToken(r *http.Request) string {
	if header := strings.TrimSpace(r.Header.Get("Authorization")); header != "" {
		if rest, ok := strings.CutPrefix(header, "Bearer "); ok {
			if token := strings.TrimSpace(rest); token != "" {
				return token
			}
		}
	}
	for _, header := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, part := range strings.Split(header, ",") {
			token := strings.TrimSpace(part)
			if strings.Count(token, ".") == 2 {
				return token
			}
		}
	}
	return ""
}
