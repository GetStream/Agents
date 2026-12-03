package whatsapptemplate

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type SendFailureSuite struct {
	suite.Suite
}

func TestSendFailureSuite(t *testing.T) {
	suite.Run(t, new(SendFailureSuite))
}

func (s *SendFailureSuite) TestAClosedWindowIsNotRetried() {
	s.Equal(Failure{Message: "WhatsApp refused the message because the person last wrote more than 24 hours ago: " +
		"send an approved template instead"}, SendFailure(131047))
}

func (s *SendFailureSuite) TestAMarketingMessageHeldBackWaitsADay() {
	s.Equal(Failure{Message: "WhatsApp held the template back to protect the person from too many marketing messages: " +
		"do not send it again for 24 hours"}, SendFailure(131049))
}

func (s *SendFailureSuite) TestAVariableCountMetaRefusesAsksToReadTheTemplateAgain() {
	s.Equal(Failure{Message: "WhatsApp says the number of variables does not match the template: read the template again, " +
		"then send a value for each of its variables"}, SendFailure(132000))
}

func (s *SendFailureSuite) TestATemplateMetaDoesNotHaveAsksForAnotherTemplate() {
	s.Equal(Failure{Message: "the template does not exist on WhatsApp in this language or is not approved: " +
		"use another template"}, SendFailure(132001))
}

func (s *SendFailureSuite) TestAPausedTemplateAsksForAnotherTemplate() {
	s.Equal(Failure{Message: "the template is paused on WhatsApp because of its low quality: use another template"},
		SendFailure(132015))
}

func (s *SendFailureSuite) TestADisabledTemplateAsksForAnotherTemplate() {
	s.Equal(Failure{Message: "the template is disabled on WhatsApp for good because of its low quality: " +
		"use another template"}, SendFailure(132016))
}

func (s *SendFailureSuite) TestARateLimitOrAnOutageCanBeRetried() {
	for _, code := range []int{4, 80007, 130429, 131056, 131000, 131016} {
		s.Equal(Failure{Message: "WhatsApp could not send the template now: try again in a few minutes", Retry: true},
			SendFailure(code), "code %d", code)
	}
}

func (s *SendFailureSuite) TestAPersonWhoOptedOutOfMarketingIsNotMessagedAgain() {
	s.Equal(Failure{Message: "the person has chosen to stop receiving marketing messages from this business on " +
		"WhatsApp: do not send this person a marketing template again"}, SendFailure(131050))
}

func (s *SendFailureSuite) TestAMessageWhatsAppCannotDeliverAsksToCheckThePersonsWhatsApp() {
	s.Equal(Failure{Message: "WhatsApp could not deliver the message to this person: ask them another way to check " +
		"that they can use WhatsApp and have its latest version"}, SendFailure(131026))
}

func (s *SendFailureSuite) TestATemplateParameterIssueAsksToCheckEachValue() {
	s.Equal(Failure{Message: "WhatsApp found an issue with the values sent for the template: read the template " +
		"again and check each value"}, SendFailure(132018))
}

func (s *SendFailureSuite) TestAnyOtherCodeIsNamedAndNotRetried() {
	s.Equal(Failure{Message: "WhatsApp refused the template with error code 131037"}, SendFailure(131037))
}
