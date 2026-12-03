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

func (s *SendFailureSuite) TestAClosedWindowAsksForATemplate() {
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

func (s *SendFailureSuite) TestARateLimitOrAnOutageAsksToTryAgainLater() {
	for _, code := range []int{4, 80007, 130429, 131056, 131000, 131016} {
		s.Equal(Failure{Message: "WhatsApp could not send the template now: try again in a few minutes"},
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

func (s *SendFailureSuite) TestARestrictedAccountAsksToSendNoMoreTemplates() {
	for _, code := range []int{368, 131031} {
		s.Equal(Failure{Message: "WhatsApp has restricted this WhatsApp Business Account for breaking one of its policies: " +
			"do not send another template"}, SendFailure(code), "code %d", code)
	}
}

func (s *SendFailureSuite) TestAPaymentProblemAsksToSendNoMoreTemplates() {
	s.Equal(Failure{Message: "WhatsApp refused the template because of a problem with the payment method of this " +
		"WhatsApp Business Account: do not send another template"}, SendFailure(131042))
}

func (s *SendFailureSuite) TestASpamLimitAsksToSendNoMoreTemplates() {
	s.Equal(Failure{Message: "WhatsApp limits how many messages this phone number may send, because too many of them " +
		"were blocked or flagged as spam: do not send another template"}, SendFailure(131048))
}

func (s *SendFailureSuite) TestATemplateThatBreaksAPolicyAsksToSendNoMoreTemplates() {
	s.Equal(Failure{Message: "WhatsApp says the content of the template breaks one of its policies: " +
		"do not send another template"}, SendFailure(132007))
}

func (s *SendFailureSuite) TestAValueInTheWrongFormatAsksToCheckEachValue() {
	s.Equal(Failure{Message: "WhatsApp says a value does not have the format the template needs: read the template " +
		"again and check each value"}, SendFailure(132012))
}

func (s *SendFailureSuite) TestAnyOtherCodeIsNamedAndAsksToSendNoMoreTemplates() {
	s.Equal(Failure{Message: "WhatsApp refused the template with error code 131037, and the cause is not known: " +
		"do not send another template"}, SendFailure(131037))
}
