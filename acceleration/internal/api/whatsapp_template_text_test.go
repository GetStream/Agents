//go:build integration

package api

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge"
	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge/whatsapptemplate"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// confirmationRead is the query the bridge reads confirmationTemplate from Meta with.
var confirmationRead = url.Values{"name": {confirmationTemplate.Name}, "language": {"en_US"},
	"fields": {"name,language,status,category,components"}}

// hello is the test WABA's template with a text header and a body without variables.
var hello = store.WhatsAppTemplate{Name: "hello_world", Language: "en_US"}

// toolDescriptions are the descriptions of the tool called name that the scheduling models were
// offered, in the order the models were opened.
func (s *WhatsAppChannelSuite) toolDescriptions(name string) []string {
	s.scheduledMu.Lock()
	defer s.scheduledMu.Unlock()
	var descriptions []string
	for _, model := range s.scheduled {
		model.mu.Lock()
		for _, params := range model.asked {
			for _, tool := range params.Tools {
				if tool.Name == name {
					descriptions = append(descriptions, tool.Description)
				}
			}
		}
		model.mu.Unlock()
	}
	return descriptions
}

// nextTurn has person write to the number unit again and waits until the agent's reply ends
// the turn: count messages in all reach the test's Meta.
func (s *WhatsAppChannelSuite) nextTurn(unit, person string, count int) {
	s.Require().Equal(http.StatusOK, s.deliver(s.received(unit, person, "Please send it again")))
	s.took(count)
	s.threadTurnIsFree(s.threadChannel(person))
}

// The tool's description holds the header and body of each listed template, with their
// variables, so the model knows what {{1}}, {{2}} and {{3}} are for, and it says how to name a
// header variable. Defect caught: a description that lists only names, so the model fills the
// values in the wrong order.
func (s *WhatsAppChannelSuite) TestTheToolListsTheTextOfEachTemplate() {
	waba := s.digits()
	unit := s.templateLine(waba, confirmationTemplate, hello)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}

	s.templateTurn(unit, "16505551234", 1)

	s.toldTheTool("send_whatsapp_template", `- jaspers_market_order_confirmation_v1 (en_US), header "Order confirmed", `+
		`body "Hi {{1}},\n\nThank you for your purchase! Your order number is {{2}}.`)
	s.toldTheTool("send_whatsapp_template", `Estimated delivery:  {{3}}.\n\nWe will let you know when your order ships."`)
	s.toldTheTool("send_whatsapp_template", `- hello_world (en_US), header "Hello World", body "Welcome and congratulations!!`)
	s.toldTheTool("send_whatsapp_template", `Name a variable of a text header "header." followed by its number or name, such as "header.1".`)
}

// A template Meta refuses to list is offered by name only, and the agent still answers. Defect
// caught: a failed read failing the session, so the person gets no reply at all.
func (s *WhatsAppChannelSuite) TestATemplateMetaDoesNotListIsOfferedByNameOnly() {
	unit := s.templateLine(s.digits(), confirmationTemplate)
	s.meta.readRefusal = &metaRefusal{status: http.StatusBadRequest, body: `{"error": {"message": "synthetic limit", "code": 80007}}`}

	s.templateTurn(unit, "16505551234", 1)

	descriptions := s.toolDescriptions("send_whatsapp_template")
	s.Require().NotEmpty(descriptions)
	for _, description := range descriptions {
		s.Contains(description, "- jaspers_market_order_confirmation_v1 (en_US)\n")
		s.NotContains(description, `body "`)
	}
	s.True(s.warnedOfUnreadTemplates(""), "a warn names this line's connection")
}

// warnedOfUnreadTemplates is whether the test's line logged the warn of templates whose text could
// not be read, with unread in it when not empty.
func (s *WhatsAppChannelSuite) warnedOfUnreadTemplates(unread string) bool {
	return slices.ContainsFunc(strings.Split(s.logged.String(), "\n"), func(line string) bool {
		return strings.Contains(line, "could not read the text of WhatsApp templates") &&
			strings.Contains(line, "connection="+s.config.Connectors[0].Connection.ConnectionID) &&
			strings.Contains(line, unread)
	})
}

// A template Meta does not list does not keep the next template from being read, and the warn
// counts the one not read. Defect caught: a read that stops at the first failure, so every
// template after it is offered by name only.
func (s *WhatsAppChannelSuite) TestATemplateMetaDoesNotListDoesNotHideTheTextOfTheNext() {
	waba := s.digits()
	unit := s.templateLine(waba, store.WhatsAppTemplate{Name: "no_such_template", Language: "en_US"}, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}

	s.templateTurn(unit, "16505551234", 1)

	s.toldTheTool("send_whatsapp_template", "- no_such_template (en_US)\n")
	s.toldTheTool("send_whatsapp_template", `- jaspers_market_order_confirmation_v1 (en_US), header "Order confirmed"`)
	s.True(s.warnedOfUnreadTemplates("unread=1"), "the warn counts the one template not read")
}

// The warn counts every template Meta refused to list. Defect caught: a count that stays at 1
// however many templates were not read.
func (s *WhatsAppChannelSuite) TestTheWarnCountsEveryTemplateNotRead() {
	unit := s.templateLine(s.digits(), confirmationTemplate, hello)
	s.meta.readRefusal = &metaRefusal{status: http.StatusBadRequest, body: `{"error": {"message": "synthetic limit", "code": 80007}}`}

	s.templateTurn(unit, "16505551234", 1)

	s.True(s.warnedOfUnreadTemplates("unread=2"), "the warn counts both templates")
}

// A description that read every template logs no warn. Defect caught: a warn on every session,
// which hides the lines whose reads do fail.
func (s *WhatsAppChannelSuite) TestADescriptionReadInFullLogsNoWarn() {
	waba := s.digits()
	unit := s.templateLine(waba, confirmationTemplate, hello)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}

	s.templateTurn(unit, "16505551234", 1)

	s.toldTheTool("send_whatsapp_template", `- hello_world (en_US), header "Hello World"`)
	s.False(s.warnedOfUnreadTemplates(""))
}

// Three templates on a Graph that does not answer keep the session waiting for describeTimeout
// (3 s) once, not once per template. Defect caught: a timeout on each read, so a line with many
// templates holds the person's reply for 3 s per template.
func (s *WhatsAppChannelSuite) TestTheReadsOfAllTemplatesShareOneTimeout() {
	unit := s.templateLine(s.digits(), confirmationTemplate, hello,
		store.WhatsAppTemplate{Name: "jaspers_market_plain_text_v1", Language: "en_US"})
	s.meta.holdReads = make(chan struct{})
	defer close(s.meta.holdReads)
	started := time.Now()

	s.templateTurn(unit, "16505551234", 1)

	// Twice describeTimeout: one timeout and the turn fit in it, three timeouts do not.
	s.Less(time.Since(started), 6*time.Second)
}

// Three templates whose reads each take two thirds of describeTimeout are all read, since the
// reads run at the same time. Defect caught: reads one after another, so the first uses up the
// time and the others are offered by name only.
func (s *WhatsAppChannelSuite) TestSlowReadsOfSeveralTemplatesAreAllRead() {
	waba := s.digits()
	plain := store.WhatsAppTemplate{Name: "jaspers_market_plain_text_v1", Language: "en_US"}
	unit := s.templateLine(waba, confirmationTemplate, hello, plain)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	s.meta.readDelay = 2 * time.Second

	s.templateTurn(unit, "16505551234", 1)

	for _, template := range []store.WhatsAppTemplate{confirmationTemplate, hello, plain} {
		s.toldTheTool("send_whatsapp_template", "- "+template.Name+" (en_US), ")
	}
	s.False(s.warnedOfUnreadTemplates(""))
}

// Two sessions of one line that open at the same time read a template from Meta once, and both
// are told its text. Defect caught: every session reads the template itself, so the sessions of a
// busy line multiply the reads Meta limits per hour.
func (s *WhatsAppChannelSuite) TestTwoSessionsOpeningTogetherReadATemplateOnce() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	channel := s.templateTurn(unit, person, 1)
	s.meta.mu.Lock()
	s.meta.readDelay = time.Second
	s.meta.mu.Unlock()
	before := len(s.meta.reads())
	// The first turn read confirmationTemplate, so the sessions ask for a template nobody read yet.
	bindings := slices.Clone(s.config.Connectors)
	bindings[0].Templates = []store.WhatsAppTemplate{hello}

	answers := make([][]whatsapptemplate.Template, 2)
	var sessions sync.WaitGroup
	for i := range answers {
		sessions.Add(1)
		go func() {
			defer sessions.Done()
			answer, err := s.bridge.(*channelbridge.Bridge).Templates(s.T().Context(), s.customerID(), channel, bindings)
			s.NoError(err)
			answers[i] = answer
		}()
	}
	sessions.Wait()

	s.Equal(1, len(s.meta.reads())-before, "one read for both sessions")
	for _, answer := range answers {
		s.Require().Len(answer, 1)
		s.Equal("APPROVED", answer[0].Status, "the text of the template was read")
	}
}

// A Graph that does not answer keeps the session waiting for describeTimeout only, not for the
// 20 s a send may take, and the template is offered by name only. Defect caught: the person
// waiting for Meta's read before the agent starts its reply.
func (s *WhatsAppChannelSuite) TestTheToolDoesNotWaitLongForMeta() {
	unit := s.templateLine(s.digits(), confirmationTemplate)
	s.meta.holdReads = make(chan struct{})
	defer close(s.meta.holdReads)
	started := time.Now()

	s.templateTurn(unit, "16505551234", 1)

	s.Less(time.Since(started), 10*time.Second)
	s.Require().NotEmpty(s.toolDescriptions("send_whatsapp_template"))
	s.NotContains(s.toolDescriptions("send_whatsapp_template")[0], `body "`)
}

// A read that fails is logged with Meta's host alone, never its URL. Defect caught: the URL of a
// later page, which is the paging.next Meta wrote and can hold a token, written to the log.
func (s *WhatsAppChannelSuite) TestAFailedReadIsLoggedWithTheHostOnly() {
	waba := s.digits()
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.holdReads = make(chan struct{})
	defer close(s.meta.holdReads)

	s.templateTurn(unit, "16505551234", 1)

	s.True(s.warnedOfUnreadTemplates("graph.facebook.com"), "the warn names the host")
	for _, line := range strings.Split(s.logged.String(), "\n") {
		s.NotContains(line, waba, "a log line holds the URL of the read")
	}
}

// A send reads its template from Meta and the description of the next turn does not: the
// description uses the cache, and the send never does. Defect caught: no cache, so every session
// reads Meta against the account's rate limit.
func (s *WhatsAppChannelSuite) TestEachSendReadsItsTemplateAndTheNextDescriptionDoesNot() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.templateTurn(unit, person, 2)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))

	s.nextTurn(unit, person, 4)

	s.Len(s.templatesSent(), 2)
	s.Equal([]url.Values{confirmationRead, confirmationRead, confirmationRead}, s.meta.reads(),
		"the first description and each send read the template")
}

// The template a send read is kept for the next description, even when that description could
// not read it itself. Defect caught: a send that does not refresh the cache, so a line whose
// description read failed keeps reading Meta on every turn.
func (s *WhatsAppChannelSuite) TestASendKeepsItsTemplateForTheNextDescription() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	s.meta.readRefusal = &metaRefusal{status: http.StatusBadRequest, body: `{"error": {"message": "synthetic limit", "code": 80007}}`}
	channel := s.templateTurn(unit, person, 1)
	s.meta.mu.Lock()
	s.meta.readRefusal = nil
	s.meta.mu.Unlock()
	_, err := s.bridge.(*channelbridge.Bridge).SendTemplate(s.T().Context(), s.customerID(), channel,
		confirmationTemplate.Name, confirmationTemplate.Language, orderVariables)
	s.Require().NoError(err)
	s.Require().Len(s.meta.reads(), 2)

	s.nextTurn(unit, person, 3)

	s.Len(s.meta.reads(), 2, "the second description used the template the send read")
	s.toldTheTool("send_whatsapp_template", `- jaspers_market_order_confirmation_v1 (en_US), header "Order confirmed"`)
}

// A template Meta paused after the tool's description read it is refused before it is posted:
// the send reads its status from Meta. Defect caught: a send that trusts the cached APPROVED
// status and leaves it to Meta to refuse.
func (s *WhatsAppChannelSuite) TestATemplatePausedAfterTheDescriptionIsRefusedBeforeItIsPosted() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.templateTurn(unit, person, 2)
	s.listConfirmationWith(waba, "status", "PAUSED")
	s.meta.mu.Lock()
	// Meta refuses a paused template with 132015 (support/error-codes).
	s.meta.refusal = &metaRefusal{status: http.StatusBadRequest, body: `{"error": {"message": "synthetic pause", "code": 132015}}`}
	s.meta.mu.Unlock()
	s.planTool("send_whatsapp_template", orderCall(orderVariables))

	s.nextTurn(unit, person, 3)

	s.toldTheModel(`has the status "PAUSED"`)
	s.Len(s.templatesSent(), 1)
}

// A template Meta moved to MARKETING after the tool's description read it is not sent. Meta still
// accepts the send, so only a fresh read shows the new category. Defect caught: a send that trusts
// the cached UTILITY category and sends a marketing template.
func (s *WhatsAppChannelSuite) TestATemplateMovedToMarketingAfterTheDescriptionIsNotSent() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.templateTurn(unit, person, 2)
	s.listConfirmationWith(waba, "category", "MARKETING")
	s.planTool("send_whatsapp_template", orderCall(orderVariables))

	s.nextTurn(unit, person, 3)

	s.toldTheModel("is a marketing template")
	s.Len(s.templatesSent(), 1)
}

// listConfirmationWith has the test's Meta list confirmationTemplate in waba with field set to
// value.
func (s *WhatsAppChannelSuite) listConfirmationWith(waba, field, value string) {
	changed := s.testWABATemplates()
	for _, template := range changed {
		if template["name"] == confirmationTemplate.Name {
			template[field] = value
		}
	}
	s.meta.mu.Lock()
	defer s.meta.mu.Unlock()
	s.meta.templates[waba] = [][]map[string]any{changed}
}

// A template one line read is not used for another line, even one naming the same WABA: the
// other line reads it with its own credential. Defect caught: a cache keyed by the WABA alone, so
// a customer naming another's WABA gets its templates without Meta checking its token.
func (s *WhatsAppChannelSuite) TestATemplateOneLineReadIsNotUsedForAnother() {
	waba := s.digits()
	first := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	s.templateTurn(first, "16505551234", 1)
	s.Require().Len(s.meta.reads(), 1)

	second := s.templateLine(waba, confirmationTemplate)
	s.templateTurn(second, "16505551235", 2)

	s.Len(s.meta.reads(), 2)
}

// Five sessions of a line whose template is still PENDING review read it from Meta once, and the
// tool still lists its text. Defect caught: only an approved template kept, so every session of the
// line reads Meta against the hourly limit its sends need too.
func (s *WhatsAppChannelSuite) TestFiveSessionsReadAPendingTemplateOnce() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.listConfirmationWith(waba, "status", "PENDING")

	s.templateTurn(unit, person, 1)
	for count := 2; count <= 5; count++ {
		s.nextTurn(unit, person, count)
	}

	s.Equal([]url.Values{confirmationRead}, s.meta.reads(), "one read for five sessions")
	s.toldTheTool("send_whatsapp_template", `- jaspers_market_order_confirmation_v1 (en_US), header "Order confirmed"`)
}

// Three sessions of a line whose template read Meta refuses ask Meta once, and log each warn line
// once. Defect caught: a refused read not kept, so every session reads Meta again; or warn lines on
// every session of the line.
func (s *WhatsAppChannelSuite) TestARefusedReadIsReadAndLoggedOnceAMinute() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.readRefusal = &metaRefusal{status: http.StatusBadRequest, body: `{"error": {"message": "synthetic limit", "code": 80007}}`}

	s.templateTurn(unit, person, 1)
	s.nextTurn(unit, person, 2)
	s.nextTurn(unit, person, 3)

	s.Len(s.meta.reads(), 1, "one read for three sessions")
	s.Equal(1, s.loggedForLine("could not read the text of WhatsApp templates"))
	s.Equal(1, s.loggedForLine("WhatsApp refused a template"))
}

// Two templates of one line that Meta refuses to read are logged once between them, since both
// reads are the description's. Defect caught: the description's reads not marked as such, so each
// template's refusal is logged and a line that lists many templates logs once for each.
func (s *WhatsAppChannelSuite) TestTwoRefusedReadsOfOneDescriptionAreLoggedOnce() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate, hello)
	s.meta.readRefusal = &metaRefusal{status: http.StatusBadRequest, body: `{"error": {"message": "synthetic limit", "code": 80007}}`}

	s.templateTurn(unit, person, 1)

	s.Len(s.meta.reads(), 2, "one read for each template")
	s.Equal(1, s.loggedForLine("WhatsApp refused a template"))
}

// Two sends Meta refuses on one line are each logged, with their fbtrace_id. Defect caught: the
// once-a-minute throttle of the description's refusals also applied to sends, so the second
// refusal leaves nothing for Meta's support to look up.
func (s *WhatsAppChannelSuite) TestEachRefusedSendIsLogged() {
	waba := s.digits()
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	s.meta.refusal = &metaRefusal{status: http.StatusBadRequest,
		body: `{"error": {"message": "synthetic meta text", "code": 131048, "fbtrace_id": "synthetic-trace"}}`}
	channel := s.templateTurn(unit, "16505551234", 1)

	for range 2 {
		_, err := s.bridge.(*channelbridge.Bridge).SendTemplate(s.T().Context(), s.customerID(), channel,
			confirmationTemplate.Name, confirmationTemplate.Language, orderVariables)
		s.Require().Error(err)
	}

	s.Equal(2, s.loggedForLine("step=send"))
}

// A send whose own read Meta refuses is logged, even right after the tool's description logged a
// refused read of the same line. Defect caught: the send's read sharing the description's
// once-a-minute throttle, so the send's refusal and its fbtrace_id are lost.
func (s *WhatsAppChannelSuite) TestARefusedReadOfASendIsLoggedAfterTheDescriptions() {
	waba := s.digits()
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.readRefusal = &metaRefusal{status: http.StatusBadRequest,
		body: `{"error": {"message": "synthetic limit", "code": 80007, "fbtrace_id": "synthetic-trace"}}`}
	channel := s.templateTurn(unit, "16505551234", 1)
	s.Require().Equal(1, s.loggedForLine("WhatsApp refused a template"), "the description's read")

	_, err := s.bridge.(*channelbridge.Bridge).SendTemplate(s.T().Context(), s.customerID(), channel,
		confirmationTemplate.Name, confirmationTemplate.Language, orderVariables)

	s.Require().Error(err)
	s.Equal(2, s.loggedForLine("WhatsApp refused a template"))
}

// A description that fails after one that read every template is logged. Defect caught: the
// throttle consulted before the failure, so each description that succeeds uses up the minute's
// warn, and a line that opens a session every minute never logs a failure.
func (s *WhatsAppChannelSuite) TestAFailedReadAfterASuccessfulDescriptionIsLogged() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	channel := s.templateTurn(unit, person, 1)
	bindings := slices.Clone(s.config.Connectors)
	bindings[0].Templates = []store.WhatsAppTemplate{{Name: "zz_not_listed", Language: "en_US"}}

	_, err := s.bridge.(*channelbridge.Bridge).Templates(s.T().Context(), s.customerID(), channel, bindings)

	s.Require().NoError(err)
	s.Equal(1, s.loggedForLine("could not read the text of WhatsApp templates"))
}

// loggedForLine counts the log lines with message that name the test line's connection.
func (s *WhatsAppChannelSuite) loggedForLine(message string) int {
	var count int
	for _, line := range strings.Split(s.logged.String(), "\n") {
		if strings.Contains(line, message) && strings.Contains(line, "connection="+s.config.Connectors[0].Connection.ConnectionID) {
			count++
		}
	}
	return count
}

// A config that binds the line's connection twice, the first time without templates, offers the
// templates the second binding lists. Defect caught: the first binding of the connection read as
// the line's, so the agent is offered no template and a task past the window is never run.
func (s *WhatsAppChannelSuite) TestTheTemplatesOfASecondBindingOfTheLineAreOffered() {
	waba := s.digits()
	unit := s.templateLine(waba, confirmationTemplate)
	plain := s.config.Connectors[0]
	plain.Name, plain.Templates = "whatsapp_plain", nil
	s.config.Connectors = []store.ConnectorBinding{plain, s.config.Connectors[0]}
	s.schedulingModelOn(&s.config)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}

	s.templateTurn(unit, "16505551234", 1)

	s.toldTheTool("send_whatsapp_template", `- jaspers_market_order_confirmation_v1 (en_US), header "Order confirmed"`)
}

// A Graph that does not answer is waited for once: the next session of the line gets the kept
// failure at once and does not read again. Defect caught: while Meta is slow, every turn of the
// line waits the whole describeTimeout (3 s) before its reply.
func (s *WhatsAppChannelSuite) TestAGraphThatDoesNotAnswerIsWaitedForOnce() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.holdReads = make(chan struct{})
	defer close(s.meta.holdReads)
	s.templateTurn(unit, person, 1)

	s.nextTurn(unit, person, 2)

	s.Len(s.meta.reads(), 1, "the second session did not read again")
}
