package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/scheduling"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

func answered(t *testing.T, body []byte) ErrorDetail {
	t.Helper()
	var envelope ErrorResponse
	require.NoError(t, json.Unmarshal(body, &envelope), "the error envelope: %s", body)
	return envelope.Error
}

func TestAnAPIErrorIsAnsweredWithTheStatusOfItsTypeAndTheCodeItNames(t *testing.T) {
	handler, _ := served(t, func() error { return errUnknownConfig })

	response := postSync(handler, `{"name":"jean"}`)

	require.Equal(t, http.StatusNotFound, response.Code)
	require.Equal(t, "application/json", response.Header().Get("Content-Type"))
	require.JSONEq(t, `{"error":{"message":"no such agent config","type":"not_found","code":"not_found",
		"doc_url":"https://getstream.io/agents/docs/api/errors/#not_found"}}`, response.Body.String())
}

func TestAnAPIErrorWithAComputedMessageHasTheCodeOfItsType(t *testing.T) {
	handler, _ := served(t, func() error { return conflict("that guest was already claimed") })

	response := postSync(handler, `{"name":"jean"}`)

	require.Equal(t, http.StatusConflict, response.Code)
	failure := answered(t, response.Body.Bytes())
	require.Equal(t, ErrorTypeConflict, failure.Type)
	require.Equal(t, "conflict", failure.Code)
	require.Equal(t, "that guest was already claimed", failure.Message)
}

func TestAnAPIErrorWrappedOnItsWayOutIsStillAnsweredAsItself(t *testing.T) {
	handler, logged := served(t, func() error { return stack.Wrap(errNoConfigs) })

	response := postSync(handler, `{"name":"jean"}`)

	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Equal(t, codeNotConfigured, answered(t, response.Body.Bytes()).Code)
	require.NotContains(t, logged.String(), "stack=", "a refusal is not a failure to trace")
}

func TestAnUnavailableAPIErrorSaysWhyWithA503(t *testing.T) {
	handler, _ := served(t, func() error { return unavailable("the classifier is overloaded") })

	response := postSync(handler, `{"name":"jean"}`)

	require.Equal(t, http.StatusServiceUnavailable, response.Code)
	failure := answered(t, response.Body.Bytes())
	require.Equal(t, ErrorTypeUnavailable, failure.Type)
	require.Equal(t, "the classifier is overloaded", failure.Message)
}

func TestABodyThatDoesNotValidateIsAValidationFailure(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	response := postSync(handler, `{"name":""}`)

	require.Equal(t, http.StatusBadRequest, response.Code)
	failure := answered(t, response.Body.Bytes())
	require.Equal(t, ErrorTypeInvalidRequest, failure.Type)
	require.Equal(t, codeValidationFailed, failure.Code)
	require.Contains(t, failure.Message, "body.name")
}

func TestABodyThatIsNotJSONIsAnInvalidRequest(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	response := postSync(handler, `{"name":`)

	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Equal(t, ErrorTypeInvalidRequest, answered(t, response.Body.Bytes()).Type)
}

// A constant set to another type's apierr constant would answer a failure as that other type.
func TestEveryErrorTypeIsSentUnderItsOwnName(t *testing.T) {
	for name, errorType := range map[string]ErrorType{
		"invalid_request":        ErrorTypeInvalidRequest,
		"authentication":         ErrorTypeAuthentication,
		"permission":             ErrorTypePermission,
		"payment_required":       ErrorTypePaymentRequired,
		"not_found":              ErrorTypeNotFound,
		"method_not_allowed":     ErrorTypeMethodNotAllowed,
		"not_acceptable":         ErrorTypeNotAcceptable,
		"conflict":               ErrorTypeConflict,
		"gone":                   ErrorTypeGone,
		"payload_too_large":      ErrorTypePayloadTooLarge,
		"unsupported_media_type": ErrorTypeUnsupportedMediaType,
		"rate_limited":           ErrorTypeRateLimited,
		"internal":               ErrorTypeInternal,
		"unavailable":            ErrorTypeUnavailable,
		"timeout":                ErrorTypeTimeout,
	} {
		require.Equal(t, name, string(errorType))
	}
}

func TestAStatusHumaChoseIsAnsweredAsTheTypeOfThatStatus(t *testing.T) {
	require.Equal(t, ErrorTypeUnsupportedMediaType, statusError(http.StatusUnsupportedMediaType, "x").Type)
	require.Equal(t, "x", statusError(http.StatusUnsupportedMediaType, "x").Message)
	require.Equal(t, ErrorTypeInvalidRequest, statusError(http.StatusTeapot, "x").Type, "a 4xx no type names")
	require.Equal(t, internalError(), statusError(http.StatusBadGateway, "dial tcp 10.0.0.7"),
		"a 5xx says nothing of what failed")
}

func TestANameTakenInTheStoreIsAConflictTheCallerCanFix(t *testing.T) {
	handler, logged := served(t, func() error {
		return storeFailure(stack.Wrap(store.ErrNameTaken), errAgentNameTaken)
	})

	response := postSync(handler, `{"name":"jean"}`)

	require.Equal(t, http.StatusConflict, response.Code)
	failure := answered(t, response.Body.Bytes())
	require.Equal(t, codeNameTaken, failure.Code)
	require.Equal(t, "an agent with this name already exists", failure.Message)
	require.NotContains(t, logged.String(), "stack=", "a name taken is not a failure to trace")
}

func TestASwitchUnderAnIDAnotherCustomerHasIsAConflict(t *testing.T) {
	taken := stack.Wrap(fmt.Errorf("%w: branch switch sw1", store.ErrIDTaken))
	handler, logged := served(t, func() error { return branchRefused(taken) })

	response := postSync(handler, `{"name":"jean"}`)

	require.Equal(t, http.StatusConflict, response.Code)
	require.NotContains(t, logged.String(), "stack=", "a taken id is not a failure to trace")
}

func TestARecordGoneFromTheStoreIsStillTheInvalidRequestItWas(t *testing.T) {
	gone := fmt.Errorf("%w %s", store.ErrNoSkill, "k1")
	handler, _ := served(t, func() error { return storeFailure(stack.Wrap(gone), errSkillNameTaken) })

	response := postSync(handler, `{"name":"jean"}`)

	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Equal(t, "store: there is no skill k1", answered(t, response.Body.Bytes()).Message)
}

func TestAnyOtherStoreFailureIsTheRoutersOwnAndSaysNothingOfIt(t *testing.T) {
	broken := stack.Wrap(errors.New("store: create agent config: dial tcp 10.0.0.7:5432: connection refused"))
	handler, logged := served(t, func() error { return storeFailure(broken, errAgentNameTaken) })

	response := postSync(handler, `{"name":"jean"}`)

	require.Equal(t, http.StatusInternalServerError, response.Code)
	require.Equal(t, somethingWentWrong, answered(t, response.Body.Bytes()).Message)
	require.Contains(t, logged.String(), "connection refused", "recorded for whoever looks into it")
}

// A scheduling refusal is answered with the scheduling package's own code (scheduleFailure),
// so ErrorDetail's code list has to name each one a client may branch on.
func TestEveryScheduleCodeIsNamedInTheErrorCodeList(t *testing.T) {
	field, ok := reflect.TypeFor[ErrorDetail]().FieldByName("Code")
	require.True(t, ok)
	listed := field.Tag.Get("doc")
	for _, code := range []string{
		scheduling.CodeScheduleInPast, scheduling.CodeScheduleTooFar, scheduling.CodeInvalidTimezone,
		scheduling.CodeTimezoneUnknown, scheduling.CodeInvalidRepeat, scheduling.CodeIntervalTooShort,
		scheduling.CodeInvalidSchedule, codeTooManyTasks,
	} {
		require.Contains(t, listed, code)
	}
}

// A run refused for money records the refusal's own code (deliveryReason), so the run's error
// doc has to name each code a refusal of money has that a run can carry: user_limit_reached
// is the one a limit on the end user a task is for gives, and spend_check_unavailable the one
// a run is tried again under.
func TestEveryMoneyCodeAScheduledRunCanCarryIsNamedInItsErrorDoc(t *testing.T) {
	field, ok := reflect.TypeFor[ScheduledTaskRun]().FieldByName("Error")
	require.True(t, ok)
	listed := field.Tag.Get("doc")
	for _, refusal := range []error{
		policy.ErrSuspended, policy.ErrNoCredits, policy.ErrSystemLimit, policy.ErrBudgetSpent, policy.ErrUserLimit,
		policy.ErrSpendCheckUnavailable,
	} {
		require.Contains(t, listed, policy.Code(refusal))
	}
}

// Defect: a refusal answered by hand noted its message for the access line, or nothing, where
// the message can quote what a caller or a provider sent.
func TestARefusalAnsweredByHandIsNotedByItsReasonNotItsMessage(t *testing.T) {
	refused := invalidRequest("the provider said: hunter2").Because("a fixed reason")
	for name, answer := range map[string]func(*loggedResponse){
		"writeError": func(w *loggedResponse) { writeError(w, refused) },
		"writeOperationError": func(w *loggedResponse) {
			writeOperationError(humatest.NewContext(nil, httptest.NewRequest(http.MethodGet, "/", nil), w), refused)
		},
	} {
		t.Run(name, func(t *testing.T) {
			noted := &loggedResponse{ResponseWriter: httptest.NewRecorder()}

			answer(noted)

			require.Equal(t, apierr.LoggedReason("a fixed reason"), noted.reason)
			require.Equal(t, refused.Code, noted.refusal)
		})
	}
}

func TestAFieldTheSchemaRefusesIsNamedWithASentenceForAPerson(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	response := postSync(handler, `{"name":""}`)

	require.Equal(t, http.StatusBadRequest, response.Code)
	failure := answered(t, response.Body.Bytes())
	require.Equal(t, "validation_failed", failure.Code)
	require.Equal(t, map[string]string{"name": "Enter a value."}, failure.ExceptionFields)
	require.Contains(t, failure.Message, "(body.name")
}

func TestATooLongValueIsToldTheMostCharacters(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	failure := answered(t, postSync(handler, `{"name":"x","code":"abcdefghi"}`).Body.Bytes())

	require.Equal(t, map[string]string{"code": "Use at most 8 characters."}, failure.ExceptionFields)
}

func TestATooShortValueIsToldTheLeastCharacters(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	failure := answered(t, postSync(handler, `{"name":"x","code":"ab"}`).Body.Bytes())

	require.Equal(t, map[string]string{"code": "Use at least 3 characters."}, failure.ExceptionFields)
}

func TestAValueOutsideTheListIsToldTheChoices(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	failure := answered(t, postSync(handler, `{"name":"x","kind":"c"}`).Body.Bytes())

	text := failure.ExceptionFields["kind"]
	require.True(t, strings.HasPrefix(text, "Choose one of: "), text)
	require.Contains(t, text, "a")
	require.Contains(t, text, "b")
}

func TestANumberAboveTheMostIsToldTheBound(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	failure := answered(t, postSync(handler, `{"name":"x","count":10}`).Body.Bytes())

	require.Equal(t, map[string]string{"count": "Use a number no greater than 9."}, failure.ExceptionFields)
}

func TestANumberBelowTheLeastIsToldTheBound(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	failure := answered(t, postSync(handler, `{"name":"x","count":0}`).Body.Bytes())

	require.Equal(t, map[string]string{"count": "Use a number no less than 1."}, failure.ExceptionFields)
}

func TestAValueOfTheWrongFormatIsToldToCheckIt(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	failure := answered(t, postSync(handler, `{"name":"x","code":"ABC"}`).Body.Bytes())

	require.Equal(t, map[string]string{"code": "Check the format of this value."}, failure.ExceptionFields)
}

func TestTheFirstProblemOfAFieldIsTheOneSent(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	failure := answered(t, postSync(handler, `{"name":"x","code":"A!"}`).Body.Bytes())

	require.Equal(t, map[string]string{"code": "Use at least 3 characters."}, failure.ExceptionFields)
}

func TestAFieldOfAnArrayItemIsNamedWithItsIndexAsAPart(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	failure := answered(t, postSync(handler, `{"name":"x","items":[{"name":"y"},{"name":""}]}`).Body.Bytes())

	require.Equal(t, map[string]string{"items.1.name": "Enter a value."}, failure.ExceptionFields)
}

func TestAMissingPropertyIsNamedAtItsOwnPath(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	nested := answered(t, postSync(handler, `{"name":"x","items":[{}]}`).Body.Bytes())
	top := answered(t, postSync(handler, `{}`).Body.Bytes())

	require.Equal(t, map[string]string{"items.0.name": "Enter a value."}, nested.ExceptionFields)
	require.Equal(t, map[string]string{"name": "Enter a value."}, top.ExceptionFields)
}

func TestAQueryParameterIsNamedWithItsLocation(t *testing.T) {
	handler, _ := served(t, func() error { return nil })
	request := httptest.NewRequest(http.MethodPost, "/v1/agents/sync?limit=0", strings.NewReader(`{"name":"x"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	require.Equal(t, map[string]string{"query.limit": "Use a number no less than 1."}, answered(t, response.Body.Bytes()).ExceptionFields)
}

func TestABodyThatIsNotJSONHasNoExceptionFields(t *testing.T) {
	handler, _ := served(t, func() error { return nil })

	response := postSync(handler, `not json`)

	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Empty(t, answered(t, response.Body.Bytes()).ExceptionFields)
}
