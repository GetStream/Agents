//go:build integration

package api

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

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
// variables, so the model knows what {{1}}, {{2}} and {{3}} are for. Defect caught: a description
// that lists only names, so the model fills the values in the wrong order.
func (s *WhatsAppChannelSuite) TestTheToolListsTheTextOfEachTemplate() {
	waba := s.digits()
	unit := s.templateLine(waba, confirmationTemplate, hello)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}

	s.templateTurn(unit, "16505551234", 1)

	s.toldTheTool("send_whatsapp_template", `- jaspers_market_order_confirmation_v1 (en_US), header "Order confirmed", `+
		`body "Hi {{1}},\n\nThank you for your purchase! Your order number is {{2}}.`)
	s.toldTheTool("send_whatsapp_template", `Estimated delivery:  {{3}}.\n\nWe will let you know when your order ships."`)
	s.toldTheTool("send_whatsapp_template", `- hello_world (en_US), header "Hello World", body "Welcome and congratulations!!`)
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
	s.True(slices.ContainsFunc(strings.Split(s.logged.String(), "\n"), func(line string) bool {
		return strings.Contains(line, "could not read the text of WhatsApp templates") &&
			strings.Contains(line, "connection="+s.config.Connectors[0].Connection.ConnectionID)
	}), "a warn names this line's connection")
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

// Two sends within templateTTL read Meta's template list once: the read for the tool's
// description serves the first turn's send and the second turn. Defect caught: no cache, so every
// session and every send reads Meta against the account's rate limit.
func (s *WhatsAppChannelSuite) TestTwoSendsWithinTheTTLReadTheTemplateOnce() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.templateTurn(unit, person, 2)
	s.planTool("send_whatsapp_template", orderCall(orderVariables))

	s.nextTurn(unit, person, 4)

	s.Len(s.templatesSent(), 2)
	s.Equal([]url.Values{confirmationRead}, s.meta.reads())
}

// A template Meta paused after the bridge read it is still refused: Meta's answer to the send
// decides, and the next call reads the paused status from Meta and sends nothing. Defect caught:
// the cached APPROVED template trusted after Meta refused it, so every later call posts it again.
func (s *WhatsAppChannelSuite) TestAPausedTemplateIsStillRefused() {
	waba, person := s.digits(), "16505551234"
	unit := s.templateLine(waba, confirmationTemplate)
	s.meta.templates[waba] = [][]map[string]any{s.testWABATemplates()}
	s.planTool("send_whatsapp_template", orderCall(orderVariables))
	s.templateTurn(unit, person, 2)
	paused := s.testWABATemplates()
	for _, template := range paused {
		if template["name"] == confirmationTemplate.Name {
			template["status"] = "PAUSED"
		}
	}
	s.meta.mu.Lock()
	s.meta.templates[waba] = [][]map[string]any{paused}
	// Meta refuses a paused template with 132015 (support/error-codes).
	s.meta.refusal = &metaRefusal{status: http.StatusBadRequest, body: `{"error": {"message": "synthetic pause", "code": 132015}}`}
	s.meta.mu.Unlock()
	s.planTool("send_whatsapp_template", orderCall(orderVariables))

	s.nextTurn(unit, person, 3)

	s.toldTheModel("the template is paused on WhatsApp")
	s.Equal([]url.Values{confirmationRead}, s.meta.reads(), "the refused send used the template read in the first turn")
	s.planTool("send_whatsapp_template", orderCall(orderVariables))

	s.nextTurn(unit, person, 4)

	s.toldTheModel(`has the status "PAUSED"`)
	s.Len(s.meta.reads(), 3, "the tool's description and the send read the template again")
	s.Len(s.templatesSent(), 1)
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
