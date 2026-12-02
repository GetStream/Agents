package authit

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// The modes a router authenticates in (AUTH_IT_MODE).
const (
	ModeProxy  = "proxy"
	ModeAPIKey = "api_key"
	ModeNoAuth = "noauth"
)

// The ways a run signs tokens (AUTH_IT_SIGNER).
const (
	SignerStreamSecret = "stream-secret"
	SignerES256        = "es256-pem"
	SignerUnsigned     = "unsigned"
)

// App is an app's key and what its tokens are signed with. Neither is ever printed.
type App struct {
	Key    string
	Secret string
}

// Env is the contract every SDK's live suite reads (refactor-api.md §4).
type Env struct {
	// URL is the gateway or router the cases run against (AUTH_IT_URL).
	URL string
	// RouterURL is the router with nothing in front of it, for the rows that go around the
	// gateway (AUTH_IT_ROUTER_URL); empty when the run cannot reach it.
	RouterURL string
	Mode      string
	Signer    string
	Stage     string
	// Where is L for a local run and S for staging (AUTH_IT_ENV: local or staging).
	Where string
	Heavy bool
	App   App
	// Fixtures are further apps by name: AUTH_IT_FIXTURE_<NAME>_API_KEY and _SECRET.
	Fixtures map[string]App
}

// FromEnvironment reads Env, and says why not when the run is not configured.
func FromEnvironment() (Env, error) {
	return envFrom(os.Getenv, os.Environ())
}

func envFrom(get func(string) string, all []string) (Env, error) {
	env := Env{
		URL:       strings.TrimRight(get("AUTH_IT_URL"), "/"),
		RouterURL: strings.TrimRight(get("AUTH_IT_ROUTER_URL"), "/"),
		Mode:      get("AUTH_IT_MODE"),
		Signer:    get("AUTH_IT_SIGNER"),
		Stage:     get("AUTH_IT_STAGE"),
		Heavy:     get("AUTH_IT_HEAVY") == "1",
		App:       App{Key: get("AUTH_IT_API_KEY"), Secret: firstOf(get("AUTH_IT_SECRET"), get("AUTH_IT_PRIVATE_KEY"))},
		Fixtures:  map[string]App{},
	}
	if env.URL == "" {
		return env, fmt.Errorf("AUTH_IT_URL is not set, so there is nothing to run the matrix against")
	}
	if !slices.Contains(modes, env.Mode) {
		return env, fmt.Errorf("AUTH_IT_MODE is %q: want proxy, api_key or noauth", env.Mode)
	}
	if env.Stage == "" {
		env.Stage = "T1"
	}
	if !slices.Contains(stages, env.Stage) {
		return env, fmt.Errorf("AUTH_IT_STAGE is %q: want T1 to T5", env.Stage)
	}
	switch get("AUTH_IT_ENV") {
	case "", "local":
		env.Where = "L"
	case "staging":
		env.Where = "S"
	default:
		return env, fmt.Errorf("AUTH_IT_ENV is %q: want local or staging", get("AUTH_IT_ENV"))
	}
	if env.Signer == "" {
		env.Signer = map[string]string{ModeProxy: SignerStreamSecret, ModeAPIKey: SignerStreamSecret, ModeNoAuth: SignerUnsigned}[env.Mode]
	}
	if env.Signer == SignerES256 {
		return env, fmt.Errorf("AUTH_IT_SIGNER=es256-pem is for routers from T2 on; this runner signs HS256 until then")
	}
	if env.App.Key == "" {
		return env, fmt.Errorf("AUTH_IT_API_KEY is not set (in noauth, the customer id)")
	}
	if env.Signer != SignerUnsigned && env.App.Secret == "" {
		return env, fmt.Errorf("AUTH_IT_SECRET is not set, and signer %s needs it", env.Signer)
	}
	for _, pair := range all {
		name, _, _ := strings.Cut(pair, "=")
		fixture, found := strings.CutPrefix(name, "AUTH_IT_FIXTURE_")
		if fixture, found = strings.CutSuffix(fixture, "_API_KEY"); !found || fixture == "" {
			continue
		}
		env.Fixtures[strings.ToLower(fixture)] = App{
			Key: get(name), Secret: get("AUTH_IT_FIXTURE_" + fixture + "_SECRET"),
		}
	}
	return env, nil
}

// Missing names the first thing needs asks for that env does not have, or is empty. The
// steps' own apps count as fixtures they need.
func (e Env) Missing(needs []string, steps []Step) string {
	for _, step := range steps {
		if step.App != "" {
			needs = append(needs, "fixture:"+step.App)
		}
	}
	for _, need := range needs {
		switch {
		case need == "gateway":
			if e.Mode != ModeProxy {
				return "needs the gateway (AUTH_IT_MODE=proxy)"
			}
		case need == "router_direct":
			if e.RouterURL == "" {
				return "needs AUTH_IT_ROUTER_URL, the router with nothing in front of it"
			}
		case strings.HasPrefix(need, "fixture:"):
			name := strings.TrimPrefix(need, "fixture:")
			if _, found := e.Fixtures[name]; !found {
				return fmt.Sprintf("needs the fixture app %s (AUTH_IT_FIXTURE_%s_API_KEY)", name, strings.ToUpper(name))
			}
		case need == "restart":
			return "needs the router restarted with other settings"
		case need == "unit":
			return "covered by unit tests"
		default:
			return "needs " + need + ", which this runner does not know"
		}
	}
	return ""
}

// app is the app a step runs as.
func (e Env) app(name string) App {
	if name == "" {
		return e.App
	}
	return e.Fixtures[name]
}

func firstOf(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
