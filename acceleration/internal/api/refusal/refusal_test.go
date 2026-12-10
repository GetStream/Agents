package refusal

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/permission"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

const (
	unkeptText = "a session that is not incognito cannot be opened on this deployment: open the session with incognito: true"
	setupText  = "This agent's setup does not allow this session. " +
		"Your app's developer can see the reason by creating the session from the app's server."
	accountText = "This agent uses an account you have not connected, or one you need to connect again. " +
		"Connect or reconnect the account, then start the session again."
)

type RefusalSuite struct {
	suite.Suite
}

func TestRefusalSuite(t *testing.T) {
	suite.Run(t, new(RefusalSuite))
}

// answers checks what a caller reads: the status, type, code and message, and no header when retry is empty.
func (s *RefusalSuite) answers(err error, status int, errorType, code, message, retry string) {
	s.T().Helper()
	answer, refused := apierr.Of(err)
	s.Require().True(refused, "%v", err)
	s.Equal(status, answer.GetStatus(), message)
	s.EqualValues(errorType, answer.Type, message)
	s.Equal(code, answer.Code, message)
	s.Equal(message, answer.Message)
	s.Empty(answer.Limit, message)
	withHeaders, has := err.(interface{ GetHeaders() http.Header })
	s.Equal(retry != "", has, message)
	if has {
		s.Equal(http.Header{"Retry-After": {retry}}, withHeaders.GetHeaders())
	}
}

// A refusal about money under another status or code would have a client pay, wait or give up when it should
// not, and one without its Retry-After would have it ask again at once.
func (s *RefusalSuite) TestARefusalAboutMoneyKeepsItsAnswer() {
	for _, row := range []struct {
		err                            error
		status                         int
		errorType, code, message, wait string
	}{
		{policy.ErrSuspended, 403, "permission", "account_suspended", "this organization is suspended; contact support", ""},
		{policy.ErrNoCredits, 402, "payment_required", "insufficient_credits", "no credit left", ""},
		{policy.ErrTopUpRequired, 402, "payment_required", "top_up_required", "a top-up is required first", ""},
		{policy.ErrSystemLimit, 402, "payment_required", "system_limit_reached", "the organization's spend hard limit is reached", ""},
		{policy.ErrBudgetSpent, 402, "payment_required", "spend_limit_reached", "the spend limit is reached", ""},
		{policy.ErrUserLimit, 429, "rate_limited", "user_limit_reached", "the user's spend limit is reached", ""},
		{policy.ErrSpendCheckUnavailable, 503, "unavailable", "spend_check_unavailable",
			"could not share spend with the other routers; retry shortly", "5"},
	} {
		s.answers(RefusedRequest(row.err), row.status, row.errorType, row.code, row.message, row.wait)
		answer, refused := MoneyError(row.err)
		s.True(refused, row.code)
		s.answers(answer, row.status, row.errorType, row.code, row.message, "")
		s.True(MoneyCode(row.code), row.code)
	}
}

// The errors around a refusal can say what the router was doing. The answer leaves out the text of every wrapper outside the one directly around the refusal.
func (s *RefusalSuite) TestARefusalAboutMoneyReadsAsThePolicyWroteIt() {
	for _, row := range []struct {
		err     error
		message string
	}{
		{policy.Refusal("insufficient_credits", false), "no credit left"},
		{fmt.Errorf("open session: %w", policy.Refusal("insufficient_credits", false)), "no credit left"},
		{fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", policy.Refusal("insufficient_credits", false))), "no credit left"},
		{fmt.Errorf("%w: %w", session.ErrInvalid, policy.Refusal("insufficient_credits", false)), "no credit left"},
		{errors.Join(errors.New("first"), policy.ErrNoCredits), "no credit left"},
		{errors.Join(fmt.Errorf("first: %w", policy.ErrNoCredits), fmt.Errorf("second: %w", policy.ErrNoCredits)), "first: policy: no credit left"},
		{fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", policy.ErrNoCredits)), "inner: policy: no credit left"},
		{errors.Join(errors.New("first"), fmt.Errorf("outer: %w", policy.ErrNoCredits)), "outer: policy: no credit left"},
	} {
		answer, refused := MoneyError(row.err)
		s.True(refused, "%v", row.err)
		s.answers(answer, 402, "payment_required", "insufficient_credits", row.message, "")
	}
}

// An error that only reads like a refusal about money would be answered as one.
func (s *RefusalSuite) TestAnyOtherErrorIsNotAboutMoney() {
	for _, err := range []error{nil, errors.New("policy: no credit left"), session.ErrInvalid, policy.ErrSandboxLimit} {
		answer, refused := MoneyError(err)
		s.False(refused, "%v", err)
		s.Zero(answer)
		s.Nil(MoneyHeaders(err), "%v", err)
	}
	for _, code := range []string{"", "not_configured", "rate_limited", "payment_required"} {
		s.False(MoneyCode(code), code)
	}
}

// A Retry-After on a refusal with no known end would have the client ask again too early.
func (s *RefusalSuite) TestARefusalWithNoKnownEndHasNoRetryAfter() {
	s.Equal(http.Header{"Retry-After": {"5"}}, MoneyHeaders(fmt.Errorf("outer: %w", policy.ErrSpendCheckUnavailable)))
	for _, err := range []error{policy.ErrUserLimit, policy.Refusal("user_limit_reached", false), policy.ErrNoCredits, policy.ErrBudgetSpent} {
		s.Nil(MoneyHeaders(err), "%v", err)
	}
}

// A refusal answered as another one, or not at all, would send the caller a 500 or the wrong thing to correct.
func (s *RefusalSuite) TestARefusedRequestKeepsItsAnswer() {
	for _, row := range []struct {
		err                      error
		status                   int
		errorType, code, message string
	}{
		{session.ErrNoStreamKeys, 400, "invalid_request", "not_configured", unkeptText},
		{session.ErrStreamKeysRejected, 400, "invalid_request", "not_configured", unkeptText},
		{routing.ErrCustomerKeyUnavailable, 503, "unavailable", "unavailable",
			"Your provider key for this model could not be read because the key that protects it is unavailable. " +
				"Nothing was sent to the provider. Try again in a few minutes."},
		{store.ErrCallUnchecked, 503, "unavailable", "unavailable", "could not tell whose call that session id is, try again"},
		{session.ErrToolNotConfigured, 400, "invalid_request", "tool_not_configured",
			"outer: session: no tool group of the agent's config names the tool: " +
				"name it in a tool group under tools in agent.yaml or the agent config"},
		{session.ErrNoMemory, 400, "invalid_request", "not_configured", "memory is not available: no memory provider configured"},
		{session.ErrNotConfigured, 400, "invalid_request", "not_configured", "this deployment is not set up for this session"},
		{conversation.ErrNotYours, 404, "not_found", "not_found", "no such session"},
		{conversation.ErrAlreadyOpen, 409, "conflict", "conflict", "outer: conversation is already open"},
	} {
		s.answers(RefusedRequest(fmt.Errorf("outer: %w", row.err)), row.status, row.errorType, row.code, row.message, "")
	}
}

// A device refused for a permission would read a 500, or a 403 with another code, when it
// should read which permissions to ask for.
func (s *RefusalSuite) TestADeniedErrorIsAPermissionDenied() {
	denied := &permission.DeniedError{Missing: []permission.Name{permission.SessionVoice}}
	s.answers(RefusedRequest(stack.Wrap(denied)), 403, "permission", "permission_denied", denied.Error(), "")
	s.Contains(denied.Error(), `"session.voice"`)
}

// A refusal taken out of the list would send the caller a 500 that says nothing of what to correct.
func (s *RefusalSuite) TestACallersMistakeIsAnsweredInItsOwnWords() {
	for _, row := range []struct {
		err     error
		message string
	}{
		{session.ErrInvalid, "session: invalid request"},
		{conversation.ErrInvalid, "conversation: invalid request"},
		{agent.ErrInvalid, "agent: invalid request"},
		{harness.ErrInvalid, "harness: invalid skills or tools"},
		{routing.ErrRequest, "routing: the request was refused"},
		{routing.ErrModelNotAllowed, "routing: your policy does not allow this model"},
		{session.ErrNoStreamApp, "session: this app has no Stream app to keep the conversation in: " +
			"call through the gateway with this app's own Stream keys, or open an incognito session"},
		{session.ErrAppStreamKeysRejected, "session: Stream refused this app's Stream app keys, and a session that is not " +
			"incognito is kept in that Stream app: give this app Stream keys that Stream accepts, or open the session with incognito: true"},
		{session.ErrNoAgentChannelType, "session: this app's Stream app has no agent channel type to keep the conversation in"},
		{session.ErrUnsafeAgentChannelType, "session: this app's Stream app lets clients make, change or join agent channels, " +
			"so a conversation kept there could be rewritten by anybody: restrict the channel type's grants"},
		{session.ErrConversationReadOnly, "session: this conversation is kept in the router's shared Stream app and can only be read there: fork it to carry on"},
		{session.ErrConversationElsewhere, "session: this conversation is kept in another Stream app than this call is made in: fork it to carry on"},
		{session.ErrMemoryRegion, "session: memory is kept in region us only, so a session in another region cannot remember"},
		{streamapp.ErrStreamAppMoved, "streamapp: this was written in another Stream app"},
		{streamapp.ErrReadOnly, "streamapp: this is kept in the shared app and can only be read"},
		{conversation.ErrResponseRunning, "a response is already running"},
		{conversation.ErrCommandNotFound, "command not found"},
		{sts.ErrNoText, "sts: this model does not take typed turns"},
		{sts.ErrNoImages, "sts: this model does not accept images"},
		{sts.ErrNoTools, "sts: this model does not call tools"},
		{sts.ErrInstructionsFixed, "sts: this model takes its instructions only when the session opens"},
		{sts.ErrToolsFixed, "sts: this model takes its tools only when the session opens"},
		{sts.ErrNoCallUpdates, "sts: this model cannot be told how an open tool call is going"},
		{tts.ErrIDSpoken, "give the next utterance an id of its own"},
		{conversation.RefusedRead("conversation belongs to another"), "conversation belongs to another"},
	} {
		s.True(session.CallerMistake(row.err), row.message)
		s.answers(RefusedRequest(fmt.Errorf("outer: %w", row.err)), 400, "invalid_request", "invalid_request", "outer: "+row.message, "")
	}
}

func (s *RefusalSuite) TestAJoinWhenStreamVideoIsNotEnabledGetsAFixedMessage() {
	joined := fmt.Errorf(`agent: join edge: streamedge: join default:call-1: join call default:call-1: `+
		`code: , message: JoinCall failed with error: "video is not enabled on this server": %w`, agent.ErrNoVideo)

	var refused apierr.APIError
	s.Require().ErrorAs(RefusedRequest(joined), &refused)
	s.Equal(http.StatusBadRequest, refused.GetStatus())
	s.Equal("invalid_request", refused.Code)
	s.Equal("Stream Video is not enabled for the Stream app of the call", refused.Message)
	s.True(session.CallerMistake(joined), "it is still a mistake of the caller")
}

// The text of any other error can name the database, so it goes on unchanged to be answered as a 500.
func (s *RefusalSuite) TestAnyOtherErrorGoesOnUnchanged() {
	s.NoError(RefusedRequest(nil))
	for _, err := range []error{
		errors.New("dial tcp 10.0.0.7"), session.ErrSessionExists, session.ErrNoAgentCallType,
		streamapp.ErrDeploymentAppUnknown, session.ErrConnectorSetup, session.ErrConnectorAccount, policy.ErrPromptInjection,
	} {
		s.False(session.CallerMistake(err), "%v", err)
		s.Same(err, RefusedRequest(err))
	}
}

// An error can be two refusals at once. The wrong one of them would tell the caller to correct the wrong thing.
func (s *RefusalSuite) TestTheFirstOfTwoRefusalsIsAnswered() {
	for _, row := range []struct {
		first, second error
		code, message string
	}{
		{policy.ErrSuspended, policy.ErrNoCredits, "account_suspended", "this organization is suspended; contact support"},
		{policy.ErrNoCredits, policy.ErrTopUpRequired, "insufficient_credits", "no credit left"},
		{policy.ErrTopUpRequired, policy.ErrSystemLimit, "top_up_required", "a top-up is required first"},
		{policy.ErrSystemLimit, policy.ErrBudgetSpent, "system_limit_reached", "the organization's spend hard limit is reached"},
		{policy.ErrBudgetSpent, policy.ErrUserLimit, "spend_limit_reached", "the spend limit is reached"},
		{policy.ErrUserLimit, policy.ErrSpendCheckUnavailable, "user_limit_reached", "the user's spend limit is reached"},
		{policy.ErrNoCredits, session.ErrNoStreamKeys, "insufficient_credits", "no credit left"},
		{session.ErrNoStreamKeys, routing.ErrCustomerKeyUnavailable, "not_configured", unkeptText},
		{routing.ErrCustomerKeyUnavailable, store.ErrCallUnchecked, "unavailable", apierr.ErrProviderKeyUnavailable.Message},
		{store.ErrCallUnchecked, session.ErrToolNotConfigured, "unavailable", "could not tell whose call that session id is, try again"},
		{session.ErrToolNotConfigured, session.ErrNoMemory, "tool_not_configured",
			"memory is unavailable; configure the backend memory provider\nsession: no tool group of the agent's config names the tool: " +
				"name it in a tool group under tools in agent.yaml or the agent config"},
		{session.ErrNoMemory, session.ErrNotConfigured, "not_configured", "memory is not available: no memory provider configured"},
		{session.ErrNotConfigured, conversation.ErrNotYours, "not_configured", "this deployment is not set up for this session"},
		{conversation.ErrNotYours, conversation.ErrAlreadyOpen, "not_found", "no such session"},
		{conversation.ErrAlreadyOpen, session.ErrInvalid, "conflict", "session: invalid request\nconversation is already open"},
		{conversation.ErrNotYours, conversation.RefusedRead("conversation belongs to another"), "not_found", "no such session"},
	} {
		answer, refused := apierr.Of(RefusedRequest(errors.Join(row.second, row.first)))
		s.Require().True(refused)
		s.Equal(row.code, answer.Code, row.message)
		s.Equal(row.message, answer.Message)
	}
}

// The reason a connector binding refused a session names the app's bindings, so a device that read it would
// learn what the app's developer set up.
func (s *RefusalSuite) TestADeviceIsNotToldWhatAConnectorBindingRefused() {
	for _, row := range []struct {
		err     error
		message string
	}{
		{session.ErrConnectorSetup, setupText},
		{session.ErrConnectorAccount, accountText},
		{errors.Join(session.ErrConnectorSetup, session.ErrConnectorAccount), accountText},
	} {
		named := fmt.Errorf("binding crm of connector salesforce: %w: %w", session.ErrInvalid, row.err)
		s.answers(RefusalFor(false, named), 400, "invalid_request", "invalid_request", row.message, "")
		s.answers(RefusedRequest(RefusalFor(false, named)), 400, "invalid_request", "invalid_request", row.message, "")
		s.Same(named, RefusalFor(true, named), "the app's server reads the full reason")
		s.ErrorContains(RefusedRequest(named), "binding crm of connector salesforce")
	}
}

// Hiding any other error would keep a device from reading what it can correct.
func (s *RefusalSuite) TestAnyOtherRefusalIsTheSameForADeviceAndAServer() {
	for _, err := range []error{errors.New("dial tcp 10.0.0.7"), session.ErrInvalid, session.ErrNoStreamKeys, policy.ErrNoCredits} {
		s.Same(err, RefusalFor(false, err))
		s.Same(err, RefusalFor(true, err))
	}
	s.NoError(RefusalFor(false, nil))
}

// The words of these shared answers are what a caller acts on.
func (s *RefusalSuite) TestTheSharedAnswersKeepTheirWords() {
	s.answers(ErrUnkept, 400, "invalid_request", "not_configured", unkeptText, "")
	s.answers(ErrSessionNotConfigured, 400, "invalid_request", "not_configured", "this deployment is not set up for this session", "")
	s.answers(ErrNoAgentCallType, 400, "invalid_request", "not_configured",
		"this app's Stream app has no agent call type, so the agent has no call to join: create it with "+
			`getstream api CreateCallType --request '{"name":"agent"}'`, "")
	s.answers(RefusedRequest(session.ErrConcurrencyLimited), 429, "rate_limited", "concurrency_limited",
		"maximum concurrent sessions reached for this agent; try again later", "")
}

// Defect: RefusedRequest gets a new refusal and session.FailureCode does not. The error frame
// then has the code of the refusal, and the stored turn has internal_error.
func (s *RefusalSuite) TestFailureCodeKnowsEachErrorThatRefusedRequestRefuses() {
	files := token.NewFileSet()
	parse := func(name string) *ast.File {
		file, err := parser.ParseFile(files, name, nil, parser.SkipObjectResolution)
		s.Require().NoError(err)
		return file
	}
	refusals := refusedErrors(parse("refusal.go"), "RefusedRequest", "unkeptAnswer")
	stored := parse(filepath.Join("..", "..", "session", "caller_mistake.go"))
	known := refusedErrors(stored, "FailureCode")
	for name := range refusedErrors(stored, "callerMistakes") {
		known[name] = true
	}
	s.Require().NotEmpty(refusals)
	for name := range refusals {
		s.True(known[name], "session.FailureCode gives no code for %s, which RefusedRequest refuses", name)
	}
}

// refusedErrors returns the names of the errors that the named functions or variables of file
// compare an error with: the second argument of errors.Is and each element of an []error.
func refusedErrors(file *ast.File, names ...string) map[string]bool {
	found := map[string]bool{}
	add := func(expr ast.Expr) {
		name := ""
		switch typed := expr.(type) {
		case *ast.Ident:
			name = typed.Name
		case *ast.SelectorExpr:
			name = typed.Sel.Name
		}
		// A local variable, such as the loop variable of unkeptAnswer, is not the name of an error.
		if strings.HasPrefix(name, "Err") {
			found[name] = true
		}
	}
	for _, declaration := range file.Decls {
		var body ast.Node
		switch typed := declaration.(type) {
		case *ast.FuncDecl:
			if slices.Contains(names, typed.Name.Name) {
				body = typed.Body
			}
		case *ast.GenDecl:
			for _, spec := range typed.Specs {
				if value, ok := spec.(*ast.ValueSpec); ok && slices.Contains(names, value.Names[0].Name) {
					body = value
				}
			}
		}
		if body == nil {
			continue
		}
		ast.Inspect(body, func(node ast.Node) bool {
			switch typed := node.(type) {
			case *ast.CallExpr:
				if call, ok := typed.Fun.(*ast.SelectorExpr); ok && call.Sel.Name == "Is" && len(typed.Args) == 2 {
					add(typed.Args[1])
				}
				if call, ok := typed.Fun.(*ast.SelectorExpr); ok && call.Sel.Name == "CallerMistake" {
					found["CallerMistake"] = true
				}
				if call, ok := typed.Fun.(*ast.Ident); ok && call.Name == "CallerMistake" {
					found["CallerMistake"] = true
				}
			case *ast.CompositeLit:
				if array, ok := typed.Type.(*ast.ArrayType); ok {
					if element, ok := array.Elt.(*ast.Ident); ok && element.Name == "error" {
						for _, value := range typed.Elts {
							add(value)
						}
					}
				}
			}
			return true
		})
	}
	return found
}
