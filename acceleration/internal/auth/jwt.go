package auth

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"

	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// JWTClaims is the payload signed with Ed25519 (EdDSA) and sent to the router.
//
// In proxied mode the gateway resolves customer_id and app_id from api_key and
// signs the token with its private key. In api_key mode the customer's server
// signs the token with its private key and the router resolves customer_id and
// app_id from the app's stored public key. In noauth mode SDKs include
// customer_id and app_id directly and signature verification is skipped.
type JWTClaims struct {
	jwt.RegisteredClaims
	Kind            string   `json:"kind,omitempty"`
	UserID          string   `json:"user_id,omitempty"`
	CustomerID      string   `json:"customer_id,omitempty"`
	AppID           string   `json:"app_id,omitempty"`
	UsageCategories []string `json:"usage_categories,omitempty"`
	Team            string   `json:"team,omitempty"`
}

// PublicKeyApp is the tenant and Ed25519 public key an api_key resolves to.
// Only the public key is stored; the private signing key never leaves the caller.
type PublicKeyApp struct {
	OrganizationID string
	AppID          string
	PublicKey      ed25519.PublicKey
}

// PublicKeyLookup resolves a public api_key to its app and Ed25519 public key.
type PublicKeyLookup func(ctx context.Context, apiKey string) (PublicKeyApp, error)

// ParseEd25519PublicKey parses a PEM-encoded PKIX Ed25519 public key.
func ParseEd25519PublicKey(publicKeyPEM string) (ed25519.PublicKey, error) {
	trimmed := strings.TrimSpace(publicKeyPEM)
	if trimmed == "" {
		return nil, errors.New("auth: jwt public key is required")
	}
	parsed, err := jwt.ParseEdPublicKeyFromPEM([]byte(trimmed))
	if err != nil {
		return nil, fmt.Errorf("auth: parse jwt Ed25519 public key: %w", err)
	}
	key, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("auth: jwt key is not an Ed25519 public key")
	}
	return key, nil
}

// NewJWT verifies gateway-signed EdDSA JWTs against one or more PEM-encoded
// Ed25519 public keys (current, plus an optional previous key during rotation).
func NewJWT(publicKeyPEMs ...string) (Authenticator, error) {
	var keys []ed25519.PublicKey
	for _, raw := range publicKeyPEMs {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		key, err := ParseEd25519PublicKey(raw)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return nil, errors.New("auth: jwt public key is required")
	}
	return jwtAuth{publicKeys: keys}, nil
}

// NewJWTWithLookup verifies EdDSA JWTs against the Ed25519 public key resolved
// from api_key (api_key mode).
func NewJWTWithLookup(lookup PublicKeyLookup) (Authenticator, error) {
	if lookup == nil {
		return nil, errors.New("auth: jwt public key lookup is required")
	}
	return jwtAuth{lookup: lookup}, nil
}

// NewJWTNoVerify parses the same JWT claims without checking the signature
// (local dev / noauth mode).
func NewJWTNoVerify() Authenticator {
	return jwtAuth{noVerify: true}
}

type jwtAuth struct {
	publicKeys []ed25519.PublicKey
	lookup     PublicKeyLookup
	noVerify   bool
}

func (j jwtAuth) Authenticate(ctx context.Context, r *http.Request) (Principal, error) {
	raw := jwtToken(r)
	if raw == "" {
		return Principal{}, ErrUnauthenticated
	}
	apiKey := strings.TrimSpace(r.URL.Query().Get(APIKeyParam))

	if j.noVerify {
		var claims JWTClaims
		if _, _, err := jwt.NewParser().ParseUnverified(raw, &claims); err != nil {
			return Principal{}, ErrUnauthenticated
		}
		return principalFromClaims(claims.CustomerID, claims.AppID, apiKey, claims)
	}

	keys := j.publicKeys
	var customerID, appID string
	if j.lookup != nil {
		if apiKey == "" {
			return Principal{}, ErrUnauthenticated
		}
		app, err := j.lookup(ctx, apiKey)
		if err != nil {
			return Principal{}, err
		}
		if len(app.PublicKey) != ed25519.PublicKeySize {
			return Principal{}, ErrUnauthenticated
		}
		keys = []ed25519.PublicKey{app.PublicKey}
		customerID = app.OrganizationID
		appID = app.AppID
	}

	claims, err := verifyEdDSA(raw, keys)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}

	if j.lookup == nil {
		customerID = claims.CustomerID
		appID = claims.AppID
	}
	return principalFromClaims(customerID, appID, apiKey, claims)
}

func verifyEdDSA(raw string, keys []ed25519.PublicKey) (JWTClaims, error) {
	for _, key := range keys {
		var claims JWTClaims
		_, err := jwt.ParseWithClaims(raw, &claims,
			func(*jwt.Token) (any, error) { return key, nil },
			// Pin EdDSA so a token cannot downgrade to "none" or confuse the public key as an HMAC secret.
			jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
			jwt.WithExpirationRequired(),
		)
		if err == nil {
			return claims, nil
		}
	}
	return JWTClaims{}, ErrUnauthenticated
}

func principalFromClaims(customerID, appID, apiKey string, claims JWTClaims) (Principal, error) {
	customerID = strings.TrimSpace(customerID)
	appID = strings.TrimSpace(appID)
	if customerID == "" || appID == "" {
		return Principal{}, ErrUnauthenticated
	}

	categories, err := jwtCategories(claims)
	if err != nil {
		return Principal{}, err
	}

	userID := strings.TrimSpace(claims.UserID)
	var kind Kind
	serverSide := false
	switch strings.ToLower(strings.TrimSpace(claims.Kind)) {
	case string(KindServer):
		kind = KindServer
		serverSide = true
		userID = ""
	case string(KindAuthenticated):
		if userID == "" {
			return Principal{}, ErrUnauthenticated
		}
		kind = KindAuthenticated
	case string(KindGuest):
		if userID == "" {
			return Principal{}, ErrUnauthenticated
		}
		kind = KindGuest
	case string(KindAnonymous):
		kind = KindAnonymous
		userID = ""
	default:
		return Principal{}, ErrUnauthenticated
	}

	return Principal{
		OrganizationID:  customerID,
		AppID:           appID,
		UserID:          userID,
		Kind:            kind,
		ServerSide:      serverSide,
		APIKey:          apiKey,
		UsageCategories: categories,
	}, nil
}

func jwtCategories(claims JWTClaims) ([]string, error) {
	var categories []string
	for _, category := range claims.UsageCategories {
		if _, isTeam := usage.TeamOf(category); isTeam {
			return nil, fmt.Errorf("%w: %s is reserved, use the team claim", ErrInvalidUsageCategories, usage.TeamPrefix)
		}
		categories = append(categories, category)
	}
	if claims.Team != "" {
		if strings.Contains(claims.Team, ":") {
			return nil, fmt.Errorf("%w: the team claim is one name of 1 to %d letters, digits, _ . and -", ErrInvalidUsageCategories, usage.MaxTeamLength)
		}
		categories = append(categories, usage.TeamPrefix+claims.Team)
	}
	return checkedCategories(categories)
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
