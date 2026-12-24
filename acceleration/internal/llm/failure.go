package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// The reasons a model provider failed a request, as FailureReason names them. Each is a
// category with fixed words (FailureReasonText), never the provider's own text, which can name
// a host or quote what the request sent.
const (
	// ReasonQuota is an account out of quota or credit: a 402, OpenAI's insufficient_quota,
	// Anthropic's credit balance too low or spend limit reached, a billing error.
	ReasonQuota = "provider_quota"
	// ReasonKeyRefused is an API key the provider does not take: a 401 or 403.
	ReasonKeyRefused = "provider_key_refused"
	// ReasonRateLimited is a 429 that is not about quota.
	ReasonRateLimited = "provider_rate_limited"
	// ReasonUnavailable is the provider failing or overloaded on its own side.
	ReasonUnavailable = "provider_unavailable"
	// ReasonTimeout is a provider that did not answer in time.
	ReasonTimeout = "provider_timeout"
)

// quotaMarkers are what providers say of an account out of quota or credit, lowercased: OpenAI's
// code and words, Anthropic's credit and spend limit refusals and billing error type, and the
// codes other OpenAI-compatible providers use. A bare "quota exceeded" is not one: Gemini says it
// of a per-minute limit too, which passes on its own.
var quotaMarkers = []string{
	"insufficient_quota", "exceeded your current quota", "credit balance is too low", "billing_error",
	"spend_limit", "insufficient_balance", "insufficient balance", "out of credit", "credits are depleted",
}

// rateMarkers are what providers say of a rate limit, lowercased: OpenAI's and Anthropic's codes
// and words, and Gemini's status for a limit it counts per minute or per day.
var rateMarkers = []string{"rate_limit", "rate limit", "resource_exhausted"}

// keyMarkers are what providers say of a key they do not take, lowercased.
var keyMarkers = []string{"invalid_api_key", "incorrect api key", "authentication_error", "invalid x-api-key"}

// FailureReason is the category of a model provider's failure in err, or "" when nothing names
// one. It reads the status and words the provider SDKs put in their errors ("429 Too Many
// Requests", "insufficient_quota"), so it needs no provider's types.
func FailureReason(err error) string {
	if err == nil || errors.Is(err, context.Canceled) {
		return ""
	}
	said := strings.ToLower(err.Error())
	switch {
	case hasAny(said, quotaMarkers) || hasStatus(said, http.StatusPaymentRequired):
		return ReasonQuota
	case hasAny(said, keyMarkers) || hasStatus(said, http.StatusUnauthorized) || hasStatus(said, http.StatusForbidden):
		return ReasonKeyRefused
	case hasStatus(said, http.StatusTooManyRequests) || hasAny(said, rateMarkers):
		return ReasonRateLimited
	case errors.Is(err, context.DeadlineExceeded) || hasStatus(said, http.StatusGatewayTimeout):
		return ReasonTimeout
	case Transient(err) || hasStatus(said, http.StatusInternalServerError) || hasStatus(said, http.StatusBadGateway) ||
		hasStatus(said, http.StatusServiceUnavailable) || strings.Contains(said, "overloaded"):
		return ReasonUnavailable
	}
	return ""
}

// FailureReasonText is the fixed words a caller is told for reason, or "" for none.
func FailureReasonText(reason string) string {
	switch reason {
	case ReasonQuota:
		return "the model provider refused the request because its account is out of quota or credit"
	case ReasonKeyRefused:
		return "the model provider refused the API key"
	case ReasonRateLimited:
		return "the model provider is rate limiting requests; try again shortly"
	case ReasonUnavailable:
		return "the model provider is unavailable or overloaded; try again shortly"
	case ReasonTimeout:
		return "the model provider did not answer in time; try again"
	}
	return ""
}

func hasAny(said string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(said, marker) {
			return true
		}
	}
	return false
}

// hasStatus reports whether said holds an HTTP status as the providers write it: the number and
// its text as the SDKs do ("429 too many requests"), "http 429:" or "(http 429)" as the Gemini
// adapters do, or a JSON body's "code":429 with no digit after it. A bare number in a message is
// not taken for one.
func hasStatus(said string, status int) bool {
	if strings.Contains(said, strings.ToLower(fmt.Sprintf("%d %s", status, http.StatusText(status)))) ||
		strings.Contains(said, fmt.Sprintf("http %d:", status)) || strings.Contains(said, fmt.Sprintf("(http %d)", status)) {
		return true
	}
	code := fmt.Sprintf(`"code":%d`, status)
	for rest := said; ; {
		at := strings.Index(rest, code)
		if at < 0 {
			return false
		}
		rest = rest[at+len(code):]
		if rest == "" || rest[0] < '0' || rest[0] > '9' {
			return true
		}
	}
}
