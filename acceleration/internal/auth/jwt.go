package auth

import (
	"context"
	"errors"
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

// NewJWT builds an authenticator that verifies gateway-signed HS256 JWTs using
// the shared signing secret.
func NewJWT(secret string) (Authenticator, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("auth: jwt signing secret is required")
	}
	return jwtAuth{secret: []byte(secret)}, nil
}

type jwtAuth struct {
	secret []byte
}

func (j jwtAuth) Authenticate(_ context.Context, r *http.Request) (Principal, error) {
	raw := jwtToken(r)
	if raw == "" {
		return Principal{}, ErrUnauthenticated
	}

	var claims JWTClaims
	_, err := jwt.ParseWithClaims(raw, &claims,
		func(*jwt.Token) (any, error) { return j.secret, nil },
		// Pin the algorithm so a token cannot downgrade verification to "none".
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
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
