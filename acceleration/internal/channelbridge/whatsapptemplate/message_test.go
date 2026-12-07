package whatsapptemplate

import (
	"fmt"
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
		"send an approved template instead"}, SendFailure(131047, 0))
}

func (s *SendFailureSuite) TestAVariableCountMetaRefusesAsksToReadTheTemplateAgain() {
	s.Equal(Failure{Message: "WhatsApp says the number of variables does not match the template: read the template again, " +
		"then send a value for each of its variables"}, SendFailure(132000, 0))
}

func (s *SendFailureSuite) TestATemplateMetaDoesNotHaveAsksForAnotherTemplate() {
	s.Equal(Failure{Message: "the template does not exist on WhatsApp in this language or is not approved: " +
		"use another template"}, SendFailure(132001, 0))
}

func (s *SendFailureSuite) TestAPausedTemplateAsksForAnotherTemplate() {
	s.Equal(Failure{Message: "the template is paused on WhatsApp because of its low quality: use another template"},
		SendFailure(132015, 0))
}

func (s *SendFailureSuite) TestADisabledTemplateAsksForAnotherTemplate() {
	s.Equal(Failure{Message: "the template is disabled on WhatsApp for good because of its low quality: " +
		"use another template"}, SendFailure(132016, 0))
}

func (s *SendFailureSuite) TestARateLimitOrAnOutageAsksToTryAgainLater() {
	for _, code := range []int{2, 4, 80007, 130429, 131056, 131000, 131016} {
		s.Equal(Failure{Message: "WhatsApp could not send the template now: try again in a few minutes"},
			SendFailure(code, 0), "code %d", code)
	}
}

func (s *SendFailureSuite) TestAMessageWhatsAppCannotDeliverAsksToCheckThePersonsWhatsApp() {
	s.Equal(Failure{Message: "WhatsApp could not deliver the message to this person: ask them another way to check " +
		"that they can use WhatsApp and have its latest version"}, SendFailure(131026, 0))
}

func (s *SendFailureSuite) TestATemplateParameterIssueAsksToCheckEachValue() {
	s.Equal(Failure{Message: "WhatsApp found an issue with the values sent for the template: read the template " +
		"again and check each value"}, SendFailure(132018, 0))
}

func (s *SendFailureSuite) TestARestrictedAccountAsksToSendNoMoreTemplates() {
	for _, code := range []int{368, 131031} {
		s.Equal(Failure{Message: "WhatsApp has restricted this WhatsApp Business Account for breaking one of its policies: " +
			"do not send another template"}, SendFailure(code, 0), "code %d", code)
	}
}

func (s *SendFailureSuite) TestAPaymentProblemAsksToSendNoMoreTemplates() {
	s.Equal(Failure{Message: "WhatsApp refused the template because of a problem with the payment method of this " +
		"WhatsApp Business Account: do not send another template"}, SendFailure(131042, 0))
}

func (s *SendFailureSuite) TestASpamLimitAsksToSendNoMoreTemplates() {
	s.Equal(Failure{Message: "WhatsApp limits how many messages this phone number may send, because too many of them " +
		"were blocked or flagged as spam: do not send another template"}, SendFailure(131048, 0))
}

func (s *SendFailureSuite) TestATemplateThatBreaksAPolicyAsksToSendNoMoreTemplates() {
	s.Equal(Failure{Message: "WhatsApp says the content of the template breaks one of its policies: " +
		"do not send another template"}, SendFailure(132007, 0))
}

func (s *SendFailureSuite) TestAValueInTheWrongFormatAsksToCheckEachValue() {
	s.Equal(Failure{Message: "WhatsApp says a value does not have the format the template needs: read the template " +
		"again and check each value"}, SendFailure(132012, 0))
}

// A token without the permission Meta needs, such as one made only to send messages, is named as
// the cause, for each code of Meta's «Authorization errors» table (3, 10 and 200-299). Defect caught:
// a read of a messaging-only line that Meta refuses with code 3 answered «the cause is not known».
func (s *SendFailureSuite) TestAMissingPermissionNamesTheTokenAndAsksToSendNoMoreTemplates() {
	for _, code := range []int{3, 10, 131005, 200, 250, 299} {
		s.Equal(Failure{Message: "the access token of this WhatsApp line does not have a permission that WhatsApp " +
			"needs for templates: do not send another template"}, SendFailure(code, 0), "code %d", code)
	}
}

func (s *SendFailureSuite) TestAnyOtherCodeIsNamedAndAsksToSendNoMoreTemplates() {
	// 131049 and 131050 come only for a marketing message, which this package never sends. 9, 11,
	// 199 and 300 stand just outside the permission codes.
	for _, code := range []int{131037, 131049, 131050, 9, 11, 199, 300} {
		s.Equal(Failure{Message: fmt.Sprintf("WhatsApp refused the template with error code %d, and the cause is not known: "+
			"do not send another template", code)}, SendFailure(code, 0), "code %d", code)
	}
}

// Defect caught: an expired token told as a cause that is not known.
func (s *SendFailureSuite) TestAnExpiredTokenIsNamedAndAsksToSendNoMoreTemplates() {
	s.Equal(Failure{Message: "the access token of this WhatsApp line has expired: do not send another template"},
		SendFailure(190, 0))
}

// Meta's codes for a parameter it cannot use. Defect caught: the model told to stop when it could
// correct a value.
func (s *SendFailureSuite) TestARefusedParameterAsksToCheckEachValue() {
	for _, code := range []int{100, 131008, 131009} {
		s.Equal(Failure{Message: "WhatsApp refused a value sent for the template: read the template again and " +
			"check each value"}, SendFailure(code, 0), "code %d", code)
	}
}

func (s *SendFailureSuite) TestATextTooLongAsksToShortenTheValues() {
	s.Equal(Failure{Message: "WhatsApp says the text of the template is too long with these values: " +
		"read the template again and shorten the values"}, SendFailure(132005, 0))
}

// A read of the templates sends no value, so a code that says a value is wrong tells the model to
// stop there. Defect caught: a read Meta refuses for a wrong waba_id (code 100) told as a value to
// check, and the model retries with other values that fail the same way.
func (s *SendFailureSuite) TestAValueCodeOnAReadAsksToSendNoMoreTemplates() {
	for _, code := range []int{100, 131008, 131009, 132005, 132012, 132018} {
		s.Equal(Failure{Message: fmt.Sprintf("WhatsApp refused the template with error code %d, and the cause is not known: "+
			"do not send another template", code)}, ReadFailure(code), "code %d", code)
	}
}

// A read is told the codes that are not about a value as a send is. Defect caught: an expired
// token on a read told as a cause that is not known.
func (s *SendFailureSuite) TestAReadIsToldEveryOtherCodeAsASendIs() {
	for _, code := range []int{3, 190, 131005, 131048, 80007, 132001, 131037} {
		s.Equal(SendFailure(code, 0), ReadFailure(code), "code %d", code)
	}
}

// Code 100 with error_subcode 33 is an id the line's token cannot load, which no value fixes.
// Defect caught: the model told to check its values and send again.
func (s *SendFailureSuite) TestCode100WithSubcode33AsksToSendNoMoreTemplates() {
	s.Equal(Failure{Message: "WhatsApp refused the template with error code 100, and the cause is not known: " +
		"do not send another template"}, SendFailure(100, 33))
}

// Another subcode of code 100 is still a value to check. Defect caught: every code 100 told to stop.
func (s *SendFailureSuite) TestCode100WithAnotherSubcodeAsksToCheckEachValue() {
	s.Equal(Failure{Message: "WhatsApp refused a value sent for the template: read the template again and " +
		"check each value"}, SendFailure(100, 2494010))
}
