package authit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Headers and parameters the router and the gateway read today.
const (
	apiKeyHeader   = "X-Api-Key"
	authTypeHeader = "Stream-Auth-Type"
	customerHeader = "X-Customer-Id"
	userHeader     = "X-Stream-User-Id"
	appHeader      = "X-Stream-App-Id"
	// forgedApp is the app forged_headers names: any id will do, the point is whether the
	// router believes it.
	forgedApp = "authit-forged-app"
	// unknownKey is a key no app has.
	unknownKey = "authit-unknown-key"
	// wrongSecret signs bad_signature tokens.
	wrongSecret = "authit-not-the-app-secret"
)

// credential is what a step presents: where it goes and how it is sent.
type credential struct {
	base    string
	header  http.Header
	query   url.Values
	present bool
}

var placeholder = regexp.MustCompile(`\$\{([A-Za-z0-9_]+)\}`)

// expand replaces ${name} with what an earlier step captured; a name nothing captured is an
// error, since the request would otherwise go out naming the placeholder.
func expand(text string, captured map[string]string) (string, error) {
	var missing string
	out := placeholder.ReplaceAllStringFunc(text, func(match string) string {
		name := placeholder.FindStringSubmatch(match)[1]
		value, found := captured[name]
		if !found && missing == "" {
			missing = name
		}
		return value
	})
	if missing != "" {
		return "", fmt.Errorf("${%s} was not captured by an earlier step", missing)
	}
	return out, nil
}

func expandAny(value any, captured map[string]string) (any, error) {
	switch typed := value.(type) {
	case string:
		return expand(typed, captured)
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, inner := range typed {
			expanded, err := expandAny(inner, captured)
			if err != nil {
				return nil, err
			}
			out[key] = expanded
		}
		return out, nil
	case []any:
		out := make([]any, len(typed))
		for i, inner := range typed {
			expanded, err := expandAny(inner, captured)
			if err != nil {
				return nil, err
			}
			out[i] = expanded
		}
		return out, nil
	default:
		return value, nil
	}
}

// sign makes an HS256 token for claims with secret, valid for ten minutes unless claims say.
func sign(secret string, claims jwt.MapClaims) (string, error) {
	now := time.Now()
	if _, set := claims["iat"]; !set {
		claims["iat"] = now.Add(-5 * time.Second).Unix()
	}
	if _, set := claims["exp"]; !set {
		claims["exp"] = now.Add(10 * time.Minute).Unix()
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

// unsigned is a token with alg none.
func unsigned(claims jwt.MapClaims) (string, error) {
	claims["exp"] = time.Now().Add(10 * time.Minute).Unix()
	return jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
}

// credentialFor builds what step presents in env's mode, with the tokens it needs signed.
func credentialFor(env Env, step Step, captured map[string]string) (credential, error) {
	app := env.app(step.App)
	cred := credential{base: env.URL, header: http.Header{}, query: url.Values{}}
	as, err := expand(step.As, captured)
	if err != nil {
		return cred, err
	}
	kind, user, _ := strings.Cut(as, ":")

	if kind == "forged_headers" {
		// Around the gateway, writing what only the gateway may write.
		cred.base = env.RouterURL
		cred.header.Set(appHeader, forgedApp)
		cred.header.Set(authTypeHeader, "server")
		return cred, nil
	}

	if env.Mode == ModeNoAuth {
		// The router asks only which customer: kinds come from T2's claims.
		cred.header.Set(customerHeader, app.Key)
		token, err := tokenFor(kind, user, app.Secret, captured)
		if err != nil {
			return cred, err
		}
		if token != "" && env.Signer != SignerUnsigned {
			cred.header.Set("Authorization", "Bearer "+token)
		}
		return cred, nil
	}

	key := app.Key
	if kind == "unknown_key" {
		key = unknownKey
	}
	authType := "jwt"
	switch kind {
	case "server", "server_for", "expired":
		authType = "server"
	case "anonymous":
		if env.Mode == ModeProxy {
			// The gateway has a word for it; the router reads a token naming nobody.
			authType = "anonymous"
		}
	}
	if kind == "server_for" {
		cred.header.Set(userHeader, user)
	}
	token := ""
	if !(kind == "anonymous" && env.Mode == ModeProxy) {
		if token, err = tokenFor(kind, user, app.Secret, captured); err != nil {
			return cred, err
		}
	}

	switch env.Mode {
	case ModeAPIKey:
		cred.header.Set(apiKeyHeader, key)
		cred.header.Set(authTypeHeader, authType)
		if token != "" {
			cred.header.Set("Authorization", "Bearer "+token)
		}
		// A socket carries no headers of its own in a browser: the query string says the same.
		cred.query.Set("api_key", key)
		if token != "" {
			cred.query.Set("token", token)
		}
	case ModeProxy:
		// Stream's own convention: the key in the query, the token bare.
		cred.query.Set("api_key", key)
		cred.header.Set("stream-auth-type", gatewayAuthType(authType))
		cred.query.Set("stream-auth-type", gatewayAuthType(authType))
		if token != "" {
			cred.header.Set("Authorization", token)
			cred.query.Set("authorization", token)
		}
	}
	return cred, nil
}

// gatewayAuthType is the gateway's word for the router's: a backend says jwt, with a token
// that names nobody.
func gatewayAuthType(router string) string {
	if router == "server" {
		return "jwt"
	}
	return router
}

// tokenFor signs the token a credential kind presents; none and unknown kinds present none.
func tokenFor(kind, user, secret string, captured map[string]string) (string, error) {
	switch kind {
	case "server", "server_for":
		return sign(secret, jwt.MapClaims{"server": true})
	case "user":
		return sign(secret, jwt.MapClaims{"user_id": user})
	case "guest":
		return sign(secret, jwt.MapClaims{"user_id": user, "role": "guest"})
	case "anonymous":
		return sign(secret, jwt.MapClaims{})
	case "unknown_key":
		return sign(secret, jwt.MapClaims{"server": true})
	case "bad_signature":
		return sign(wrongSecret, jwt.MapClaims{"server": true})
	case "alg_none":
		return unsigned(jwt.MapClaims{"server": true})
	case "expired":
		return sign(secret, jwt.MapClaims{"server": true, "iat": time.Now().Add(-2 * time.Hour).Unix(), "exp": time.Now().Add(-time.Hour).Unix()})
	case "token":
		// Already expanded: the user part is the captured token itself.
		return user, nil
	case "none":
		return "", nil
	default:
		return "", fmt.Errorf("credential %q", kind)
	}
}

// buildRequest is step as an HTTP request in env, with the captured values filled in.
func buildRequest(env Env, step Step, captured map[string]string) (*http.Request, error) {
	cred, err := credentialFor(env, step, captured)
	if err != nil {
		return nil, err
	}
	if cred.base == "" {
		return nil, fmt.Errorf("no base URL for %s", step.As)
	}
	path, err := expand(step.Path, captured)
	if err != nil {
		return nil, err
	}
	target, err := url.Parse(cred.base + path)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if step.Body != nil {
		expanded, err := expandAny(step.Body, captured)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(expanded)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	query := target.Query()
	if step.Transport == "ws" {
		for name, values := range cred.query {
			query[name] = values
		}
		target.Scheme = strings.Replace(target.Scheme, "http", "ws", 1)
	} else if env.Mode == ModeProxy {
		// The gateway reads the key from the query on every request.
		if key := cred.query.Get("api_key"); key != "" {
			query.Set("api_key", key)
		}
	}
	target.RawQuery = query.Encode()
	request, err := http.NewRequest(step.Method, target.String(), body)
	if err != nil {
		return nil, err
	}
	request.Header = cred.header
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	return request, nil
}
