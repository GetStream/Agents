package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/openai/openai-go/v3"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// openAIRefusal is the error openai-go returns for a request the API answered with status and
// body, as an adapter hands it back from Create.
func openAIRefusal(t *testing.T, status int, body string) error {
	refused := &openai.Error{}
	require.NoError(t, refused.UnmarshalJSON([]byte(body)))
	refused.StatusCode = status
	refused.Request = httptest.NewRequest(http.MethodPost, "https://api.openai.com/v1/responses", nil)
	refused.Response = &http.Response{StatusCode: status}
	return stack.Wrap(refused)
}

// anthropicRefusal is the error anthropic-sdk-go returns for a request the API answered with
// status and body.
func anthropicRefusal(t *testing.T, status int, body string) error {
	refused := &anthropic.Error{}
	require.NoError(t, refused.UnmarshalJSON([]byte(body)))
	refused.StatusCode = status
	refused.Request = httptest.NewRequest(http.MethodPost, "https://api.anthropic.com/v1/messages", nil)
	refused.Response = &http.Response{StatusCode: status}
	return stack.Wrap(refused)
}

func TestAnOpenAIAccountOutOfQuotaIsAQuotaFailureNotARateLimit(t *testing.T) {
	err := openAIRefusal(t, http.StatusTooManyRequests, `{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota","code":"insufficient_quota"}`)

	require.Equal(t, ReasonQuota, FailureReason(err))
}

func TestAnOpenAIQuotaFailureInTheStreamIsAQuotaFailure(t *testing.T) {
	err := &ProviderFailure{Err: errors.New("openai: insufficient_quota: You exceeded your current quota")}

	require.Equal(t, ReasonQuota, FailureReason(fmt.Errorf("reply: %w", err)))
}

func TestAnAnthropicCreditBalanceTooLowIsAQuotaFailure(t *testing.T) {
	err := anthropicRefusal(t, http.StatusBadRequest, `{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API."}}`)

	require.Equal(t, ReasonQuota, FailureReason(err))
}

func TestAPaymentRequiredIsAQuotaFailure(t *testing.T) {
	require.Equal(t, ReasonQuota, FailureReason(openAIRefusal(t, http.StatusPaymentRequired, `{"message":"payment required"}`)))
}

func TestARateLimitIsARateLimit(t *testing.T) {
	err := openAIRefusal(t, http.StatusTooManyRequests, `{"message":"Rate limit reached for requests","type":"requests","code":"rate_limit_exceeded"}`)

	require.Equal(t, ReasonRateLimited, FailureReason(err))
}

// Gemini refuses spent prepaid credit with a 402 whose status is RESOURCE_EXHAUSTED, as it says a
// rate limit is, in its "http <status>: <body>" form.
func TestAGeminiAccountOutOfCreditIsAQuotaFailureNotARateLimit(t *testing.T) {
	err := &ProviderFailure{Err: errors.New(`gemini: http 402: {"error":{"code":402,"message":"Your prepayment credits are depleted.","status":"RESOURCE_EXHAUSTED"}}`)}

	require.Equal(t, ReasonQuota, FailureReason(err))
}

// The Gemini speech adapters end a refused dial with its status in brackets.
func TestAGeminiDialRefusedForCreditIsAQuotaFailure(t *testing.T) {
	err := &ProviderFailure{Err: errors.New("gemini: dial: websocket: bad handshake (http 402)")}

	require.Equal(t, ReasonQuota, FailureReason(err))
}

// A provider's own code that begins with a status's digits is no status.
func TestALongerCodeInABodyIsNoStatus(t *testing.T) {
	require.Empty(t, FailureReason(errors.New(`provider: {"error":{"code":5001,"message":"unknown model"}}`)))
	require.Equal(t, ReasonUnavailable, FailureReason(errors.New(`provider: {"error":{"code":500,"message":"internal"}}`)))
}

// Gemini says "Quota exceeded" of a per-minute limit, which passes on its own.
func TestAPerMinuteQuotaIsARateLimitNotAQuotaFailure(t *testing.T) {
	err := &ProviderFailure{Err: errors.New(`gemini: http 429: {"error":{"code":429,"message":"Quota exceeded for quota metric 'Generate Content API requests per minute'","status":"RESOURCE_EXHAUSTED"}}`), Transient: true}

	require.Equal(t, ReasonRateLimited, FailureReason(err))
}

func TestARefusedKeyIsAKeyFailure(t *testing.T) {
	require.Equal(t, ReasonKeyRefused, FailureReason(openAIRefusal(t, http.StatusUnauthorized,
		`{"message":"Incorrect API key provided.","type":"invalid_request_error","code":"invalid_api_key"}`)))
	require.Equal(t, ReasonKeyRefused, FailureReason(anthropicRefusal(t, http.StatusUnauthorized,
		`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`)))
}

func TestAnOverloadedProviderIsUnavailable(t *testing.T) {
	require.Equal(t, ReasonUnavailable, FailureReason(anthropicRefusal(t, 529,
		`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)))
	require.Equal(t, ReasonUnavailable, FailureReason(openAIRefusal(t, http.StatusServiceUnavailable, `{"message":"busy"}`)))
	require.Equal(t, ReasonUnavailable, FailureReason(&ProviderFailure{Err: errors.New("server_error"), Transient: true}))
}

func TestAProviderThatDidNotAnswerInTimeTimedOut(t *testing.T) {
	require.Equal(t, ReasonTimeout, FailureReason(fmt.Errorf("provider request timed out: %w", context.DeadlineExceeded)))
}

// A bad request, a cancel or a failure nothing names says no reason, so the caller is told only
// that something went wrong.
func TestAFailureNothingNamesHasNoReason(t *testing.T) {
	require.Empty(t, FailureReason(openAIRefusal(t, http.StatusBadRequest, `{"message":"Invalid value for 'input'."}`)))
	require.Empty(t, FailureReason(errors.New("the provider is down")))
	require.Empty(t, FailureReason(context.Canceled))
	require.Empty(t, FailureReason(nil))
	require.Empty(t, FailureReason(errors.New("the user asked about error 429 in their app")), "a bare number is no status")
}

func TestEveryReasonHasWordsAndNoneSaysNothing(t *testing.T) {
	for _, reason := range []string{ReasonQuota, ReasonKeyRefused, ReasonRateLimited, ReasonUnavailable, ReasonTimeout} {
		require.NotEmpty(t, FailureReasonText(reason), reason)
	}
	require.Empty(t, FailureReasonText(""))
}
