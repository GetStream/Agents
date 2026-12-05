package whatsapptemplate

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

// person is a made-up number in the format Meta writes a WhatsApp user's number in.
const person = "15550001111"

type TemplateSuite struct {
	suite.Suite
	// testWABA is the test account's answer to GET /{waba_id}/message_templates, read on
	// 2026-12-03 with every id and the paging cursors removed.
	testWABA []byte
	// madeUp holds templates the test account does not have, built as Meta's pages show them.
	madeUp []byte
}

func TestTemplateSuite(t *testing.T) {
	suite.Run(t, new(TemplateSuite))
}

func (s *TemplateSuite) SetupSuite() {
	var err error
	s.testWABA, err = os.ReadFile("testdata/test_waba.json")
	s.Require().NoError(err)
	s.madeUp, err = os.ReadFile("testdata/made_up.json")
	s.Require().NoError(err)
}

func (s *TemplateSuite) find(answer []byte, name, language string) Template {
	t, err := Find(answer, name, language)
	s.Require().NoError(err)
	return t
}

// sent fills the template and returns the JSON Meta would get.
func (s *TemplateSuite) sent(t Template, variables map[string]string) string {
	m, err := t.Fill(variables, person)
	s.Require().NoError(err)
	body, err := json.Marshal(m)
	s.Require().NoError(err)
	return string(body)
}

// refused fills the template and returns the refusal the model would read.
func (s *TemplateSuite) refused(t Template, variables map[string]string) string {
	_, err := t.Fill(variables, person)
	refusal, ok := errors.AsType[*Refusal](err)
	s.Require().True(ok, "want a refusal, got %v", err)
	return refusal.Error()
}

// utility returns t as a utility template. The checks of a template's parts are no part of the category
// rule, which refuses first, so the tests of those checks use the real and made-up templates they
// need, whatever category Meta gave them.
func (s *TemplateSuite) utility(t Template) Template {
	t.Category = utility
	return t
}

func (s *TemplateSuite) orderConfirmation() Template {
	return s.find(s.testWABA, "jaspers_market_order_confirmation_v1", "en_US")
}

func (s *TemplateSuite) TestTheTestAccountsOrderConfirmationIsReadAsMetaAnswersIt() {
	t := s.orderConfirmation()
	s.Equal("APPROVED", t.Status)
	s.Equal("UTILITY", t.Category)
}

func (s *TemplateSuite) TestThreeVariablesBuildMetasBody() {
	body := s.sent(s.orderConfirmation(), map[string]string{"1": "Kanat", "2": "1234", "3": "tomorrow"})

	// The header and the URL button are fixed text, so Meta takes only the body's values, in the
	// order of {{1}}, {{2}} and {{3}}.
	s.JSONEq(`{
		"messaging_product": "whatsapp",
		"recipient_type": "individual",
		"to": "15550001111",
		"type": "template",
		"template": {
			"name": "jaspers_market_order_confirmation_v1",
			"language": {"code": "en_US"},
			"components": [{
				"type": "body",
				"parameters": [
					{"type": "text", "text": "Kanat"},
					{"type": "text", "text": "1234"},
					{"type": "text", "text": "tomorrow"}
				]
			}]
		}
	}`, body)
}

func (s *TemplateSuite) TestTwoVariablesAreRefusedNamingTheThird() {
	s.Equal(`the variables do not match the template "jaspers_market_order_confirmation_v1": give a value for {{3}}`,
		s.refused(s.orderConfirmation(), map[string]string{"1": "Kanat", "2": "1234"}))
}

func (s *TemplateSuite) TestAnEmptyValueIsRefusedAsMissing() {
	s.Equal(`the variables do not match the template "jaspers_market_order_confirmation_v1": give a value for {{2}}`,
		s.refused(s.orderConfirmation(), map[string]string{"1": "Kanat", "2": "", "3": "tomorrow"}))
}

func (s *TemplateSuite) TestARepeatedPlaceholderIsListedOnce() {
	answer := []byte(`{"data":[{"name":"twice","language":"en_US","status":"APPROVED","category":"UTILITY","components":[` +
		`{"type":"BODY","text":"Hi {{1}}, yes {{1}}"}]}]}`)
	s.Equal(`the variables do not match the template "twice": give a value for {{1}}`,
		s.refused(s.find(answer, "twice", "en_US"), nil))
}

// oneComponent is a utility template whose only component is c, as Meta's answer lists it.
func (s *TemplateSuite) oneComponent(c string) Template {
	answer := []byte(`{"data":[{"name":"made_up","language":"en_US","status":"APPROVED","category":"UTILITY","components":[` + c + `]}]}`)
	return s.find(answer, "made_up", "en_US")
}

// Meta fills {{n}} with the n-th value of the list. Defect caught: the values sent in the order
// the placeholders appear, so the person reads «Order Kanat for 1234».
func (s *TemplateSuite) TestPositionalValuesAreSentInTheOrderOfTheirNumbers() {
	body := s.sent(s.oneComponent(`{"type":"BODY","text":"Order {{2}} for {{1}}"}`), map[string]string{"1": "Kanat", "2": "1234"})

	s.Contains(body, `"components":[{"type":"body","parameters":[{"type":"text","text":"Kanat"},{"type":"text","text":"1234"}]}]`)
}

// {{10}} comes after {{9}}. Defect caught: the numbers sorted as text, which puts {{10}} second.
func (s *TemplateSuite) TestATwoDigitNumberComesAfterTheOneDigitOnes() {
	text, variables := "", map[string]string{}
	for n := 1; n <= 10; n++ {
		text += " {{" + strconv.Itoa(n) + "}}"
		variables[strconv.Itoa(n)] = "v" + strconv.Itoa(n)
	}
	body := s.sent(s.oneComponent(`{"type":"BODY","text":"`+text+`"}`), variables)

	var parameters []string
	for n := 1; n <= 10; n++ {
		parameters = append(parameters, `{"type":"text","text":"v`+strconv.Itoa(n)+`"}`)
	}
	s.Contains(body, `"parameters":[`+strings.Join(parameters, ",")+`]`)
}

// A variable written twice is one variable, so it gets one value. Defect caught: two values,
// which Meta refuses with 132000 since their number does not match the template's.
func (s *TemplateSuite) TestAVariableWrittenTwiceIsSentOnce() {
	body := s.sent(s.oneComponent(`{"type":"BODY","text":"Hi {{1}}, bye {{1}}"}`), map[string]string{"1": "Kanat"})

	s.Contains(body, `"components":[{"type":"body","parameters":[{"type":"text","text":"Kanat"}]}]`)
}

// A named variable written twice gets one value too.
func (s *TemplateSuite) TestANamedVariableWrittenTwiceIsSentOnce() {
	body := s.sent(s.oneComponent(`{"type":"BODY","text":"Hi {{first_name}}, bye {{first_name}}"}`),
		map[string]string{"first_name": "Kanat"})

	s.Contains(body, `"parameters":[{"type":"text","parameter_name":"first_name","text":"Kanat"}]`)
}

// A text header numbers its own variables, and they go in the order of their numbers as the
// body's do.
func (s *TemplateSuite) TestAHeadersValuesAreSentInTheOrderOfTheirNumbers() {
	t := s.oneComponent(`{"type":"HEADER","format":"TEXT","text":"{{2}} for {{1}}"},{"type":"BODY","text":"Thanks, {{1}}"}`)
	body := s.sent(t, map[string]string{"header.1": "Kanat", "header.2": "1234", "1": "Kanat"})

	s.Contains(body, `"components":[{"type":"header","parameters":[{"type":"text","text":"Kanat"},{"type":"text","text":"1234"}]},`+
		`{"type":"body","parameters":[{"type":"text","text":"Kanat"}]}]`)
}

// Meta gives a template one parameter format, so a text that mixes them is not expected. Such a
// text still sends each value once: the numbered ones by number, then the named ones. Defect
// caught: an order that depends on where the named one stands.
func (s *TemplateSuite) TestANamedVariableGoesAfterTheNumberedOnes() {
	body := s.sent(s.oneComponent(`{"type":"BODY","text":"{{2}} {{first_name}} {{1}}"}`),
		map[string]string{"1": "a", "2": "b", "first_name": "c"})

	s.Contains(body, `"parameters":[{"type":"text","text":"a"},{"type":"text","text":"b"},`+
		`{"type":"text","parameter_name":"first_name","text":"c"}]`)
}

func (s *TemplateSuite) TestAnExtraVariableIsRefusedNamingIt() {
	s.Equal(`the variables do not match the template "jaspers_market_order_confirmation_v1": remove {{4}}, {{name}}`,
		s.refused(s.orderConfirmation(),
			map[string]string{"1": "Kanat", "2": "1234", "3": "tomorrow", "name": "Kanat", "4": "x"}))
}

func (s *TemplateSuite) TestAMissingAndAnExtraVariableAreBothNamed() {
	s.Equal(`the variables do not match the template "jaspers_market_order_confirmation_v1": `+
		`give a value for {{1}}, {{3}} and remove {{first_name}}`,
		s.refused(s.orderConfirmation(), map[string]string{"first_name": "Kanat", "2": "1234"}))
}

// The name is cut with quote.Value, at 200 bytes, so a "é" of two bytes is kept 100 times.
func (s *TemplateSuite) TestALongExtraNameIsCutTo200Bytes() {
	long := strings.Repeat("é", 300)
	message := s.refused(s.orderConfirmation(),
		map[string]string{"1": "Kanat", "2": "1234", "3": "tomorrow", long: "x"})
	s.Equal(`the variables do not match the template "jaspers_market_order_confirmation_v1": remove {{`+
		strings.Repeat("é", 100)+`}}`, message)
}

func (s *TemplateSuite) TestANamedTemplateSendsEachValueWithItsName() {
	t := s.find(s.madeUp, "order_update", "en_US")
	body := s.sent(t, map[string]string{
		"header.first_name": "Kanat", "ship_date": "Friday", "order_number": "1234",
	})

	// The phone number and quick reply buttons take no values.
	s.JSONEq(`{
		"messaging_product": "whatsapp",
		"recipient_type": "individual",
		"to": "15550001111",
		"type": "template",
		"template": {
			"name": "order_update",
			"language": {"code": "en_US"},
			"components": [
				{"type": "header", "parameters": [{"type": "text", "parameter_name": "first_name", "text": "Kanat"}]},
				{"type": "body", "parameters": [
					{"type": "text", "parameter_name": "order_number", "text": "1234"},
					{"type": "text", "parameter_name": "ship_date", "text": "Friday"}
				]}
			]
		}
	}`, body)
}

func (s *TemplateSuite) TestAHeaderVariableIsKeyedUnderHeader() {
	t := s.find(s.madeUp, "order_update", "en_US")
	s.Equal(`the variables do not match the template "order_update": `+
		`give a value for {{header.first_name}} and remove {{first_name}}`,
		s.refused(t, map[string]string{"first_name": "Kanat", "order_number": "1234", "ship_date": "Friday"}))
}

func (s *TemplateSuite) TestAPositionalHeaderAndBodyEachHaveTheirOwnFirstVariable() {
	t := s.utility(s.find(s.madeUp, "seasonal_promotion", "en_US"))
	body := s.sent(t, map[string]string{"header.1": "Summer Sale", "1": "the end of August", "2": "25OFF", "3": "25%"})

	s.JSONEq(`{
		"messaging_product": "whatsapp",
		"recipient_type": "individual",
		"to": "15550001111",
		"type": "template",
		"template": {
			"name": "seasonal_promotion",
			"language": {"code": "en_US"},
			"components": [
				{"type": "header", "parameters": [{"type": "text", "text": "Summer Sale"}]},
				{"type": "body", "parameters": [
					{"type": "text", "text": "the end of August"},
					{"type": "text", "text": "25OFF"},
					{"type": "text", "text": "25%"}
				]}
			]
		}
	}`, body)
}

func (s *TemplateSuite) TestATemplateIsFoundInItsOwnLanguage() {
	t := s.utility(s.find(s.madeUp, "seasonal_promotion", "de"))
	body := s.sent(t, map[string]string{"1": "Ende August", "2": "25OFF", "3": "25%"})

	s.JSONEq(`{
		"messaging_product": "whatsapp",
		"recipient_type": "individual",
		"to": "15550001111",
		"type": "template",
		"template": {
			"name": "seasonal_promotion",
			"language": {"code": "de"},
			"components": [{"type": "body", "parameters": [
				{"type": "text", "text": "Ende August"},
				{"type": "text", "text": "25OFF"},
				{"type": "text", "text": "25%"}
			]}]
		}
	}`, body)
}

func (s *TemplateSuite) TestATemplateWithNoVariablesIsSentWithNoComponents() {
	t := s.find(s.testWABA, "hello_world", "en_US")
	s.JSONEq(`{
		"messaging_product": "whatsapp",
		"recipient_type": "individual",
		"to": "15550001111",
		"type": "template",
		"template": {"name": "hello_world", "language": {"code": "en_US"}}
	}`, s.sent(t, nil))
}

func (s *TemplateSuite) TestATemplateNotOnTheAccountIsRefusedNamingIt() {
	_, err := Find(s.testWABA, "jaspers_market_order_confirmation_v1", "de")
	refusal, ok := errors.AsType[*Refusal](err)
	s.Require().True(ok, "want a refusal, got %v", err)
	s.Equal(`the template "jaspers_market_order_confirmation_v1" in language "de" does not exist on this WhatsApp `+
		`account: check its name and language`, refusal.Error())
}

func (s *TemplateSuite) TestALongNameIsCutInTheNotFoundRefusal() {
	_, err := Find(s.testWABA, strings.Repeat("é", 300), strings.Repeat("ü", 300))
	refusal, ok := errors.AsType[*Refusal](err)
	s.Require().True(ok, "want a refusal, got %v", err)
	s.Equal(`the template "`+strings.Repeat("é", 100)+`" in language "`+strings.Repeat("ü", 100)+
		`" does not exist on this WhatsApp account: check its name and language`, refusal.Error())
}

func (s *TemplateSuite) TestAnAnswerWithNoTemplatesFindsNone() {
	for _, answer := range []string{`{}`, `null`, `{"data": null}`, `{"data": []}`} {
		_, err := Find([]byte(answer), "hello_world", "en_US")
		_, ok := errors.AsType[*Refusal](err)
		s.True(ok, "answer %s: want a refusal, got %v", answer, err)
	}
}

func (s *TemplateSuite) TestAnAnswerThatCannotBeReadIsNoRefusal() {
	// The model cannot correct Meta's answer, so this is the router's failure, not a refusal.
	for _, answer := range []string{``, `<html>`, `{"data": {}}`, `{"data": [{"name": 7}]}`, `[]`} {
		_, err := Find([]byte(answer), "hello_world", "en_US")
		s.Require().Error(err, "answer %s", answer)
		_, ok := errors.AsType[*Refusal](err)
		s.False(ok, "answer %s: want no refusal, got %v", answer, err)
	}
}

func (s *TemplateSuite) TestATemplateThatIsNotApprovedIsRefused() {
	t := s.find(s.madeUp, "order_paused", "en_US")
	s.Equal(`the template "order_paused" has the status "PAUSED" and cannot be sent: use an approved template`,
		s.refused(t, map[string]string{"1": "1234"}))
}

func (s *TemplateSuite) TestTheStatusIsCheckedBeforeTheVariables() {
	t := s.find(s.madeUp, "order_paused", "en_US")
	s.Contains(s.refused(t, nil), `has the status "PAUSED"`)
}

func (s *TemplateSuite) TestAMarketingTemplateIsRefusedWithAnAlternative() {
	// Plain text and no variables: nothing but its category stops this real template of the test account.
	t := s.find(s.testWABA, "jaspers_market_plain_text_v1", "en_US")
	s.Equal("MARKETING", t.Category)
	s.Equal(`the template "jaspers_market_plain_text_v1" is a marketing template: use a utility template`,
		s.refused(t, nil))
}

func (s *TemplateSuite) TestAMarketingTemplateWithEveryValueIsRefused() {
	t := s.find(s.madeUp, "seasonal_promotion", "en_US")
	s.Contains(s.refused(t, map[string]string{"header.1": "Summer Sale", "1": "August", "2": "25OFF", "3": "25%"}),
		"is a marketing template")
}

func (s *TemplateSuite) TestAnotherCategoryIsRefusedNamingIt() {
	// "" is what a template with no category key decodes to, since Meta answers a category for every template.
	for _, category := range []string{"AUTHENTICATION", "TRANSACTIONAL", "utility", ""} {
		answer := []byte(`{"data":[{"name":"plain","language":"en_US","status":"APPROVED","category":` +
			strconv.Quote(category) + `,"components":[{"type":"BODY","text":"Hello."}]}]}`)
		s.Equal(`the template "plain" is in the category "`+category+`": use a utility template`,
			s.refused(s.find(answer, "plain", "en_US"), nil), "category %q", category)
	}
}

func (s *TemplateSuite) TestTheCategoryIsCheckedBeforeTheTemplatesParts() {
	// The real carousel is a marketing template: the model should hear to use a utility template, not
	// be sent to another marketing template that has no carousel.
	t := s.find(s.testWABA, "jaspers_market_media_carousel_v1", "en_US")
	s.Contains(s.refused(t, nil), "is a marketing template")
}

func (s *TemplateSuite) TestTheStatusIsCheckedBeforeTheCategory() {
	answer := []byte(`{"data":[{"name":"promo","language":"en_US","status":"PAUSED","category":"MARKETING","components":[` +
		`{"type":"BODY","text":"Hello."}]}]}`)
	s.Contains(s.refused(s.find(answer, "promo", "en_US"), nil), `has the status "PAUSED"`)
}

func (s *TemplateSuite) TestAnImageHeaderIsRefused() {
	t := s.utility(s.find(s.testWABA, "jaspers_market_image_cta_v1", "en_US"))
	s.Equal(`the template "jaspers_market_image_cta_v1" has a header of type "IMAGE", and only a text header can be `+
		`sent: use another template`, s.refused(t, nil))
}

func (s *TemplateSuite) TestAVideoHeaderIsRefused() {
	t := s.utility(s.find(s.madeUp, "video_welcome", "en_US"))
	s.Contains(s.refused(t, map[string]string{"1": "Kanat"}), `has a header of type "VIDEO"`)
}

func (s *TemplateSuite) TestADocumentHeaderIsRefused() {
	answer := []byte(`{"data":[{"name":"invoice","language":"en_US","status":"APPROVED","category":"UTILITY","components":[` +
		`{"type":"HEADER","format":"DOCUMENT"},{"type":"BODY","text":"Your invoice {{1}}."}]}]}`)
	s.Contains(s.refused(s.find(answer, "invoice", "en_US"), map[string]string{"1": "42"}), `has a header of type "DOCUMENT"`)
}

func (s *TemplateSuite) TestAGIFHeaderIsRefused() {
	answer := []byte(`{"data":[{"name":"clip","language":"en_US","status":"APPROVED","category":"UTILITY","components":[` +
		`{"type":"HEADER","format":"GIF"},{"type":"BODY","text":"Hi {{1}}."}]}]}`)
	s.Contains(s.refused(s.find(answer, "clip", "en_US"), map[string]string{"1": "Kanat"}), `has a header of type "GIF"`)
}

func (s *TemplateSuite) TestALocationHeaderIsRefused() {
	t := s.find(s.madeUp, "store_location", "en_US")
	s.Contains(s.refused(t, nil), `has a header of type "LOCATION"`)
}

func (s *TemplateSuite) TestAURLButtonWithAVariableIsRefused() {
	t := s.find(s.madeUp, "track_order", "en_US")
	s.Equal(`the template "track_order" has a URL button with a variable, which this tool cannot fill: `+
		`use another template`, s.refused(t, map[string]string{"1": "1234"}))
}

func (s *TemplateSuite) TestACarouselIsRefused() {
	t := s.utility(s.find(s.testWABA, "jaspers_market_media_carousel_v1", "en_US"))
	s.Equal(`the template "jaspers_market_media_carousel_v1" is a carousel, which this tool cannot send: `+
		`use another template`, s.refused(t, nil))
}

func (s *TemplateSuite) TestAFlowButtonIsRefused() {
	t := s.find(s.madeUp, "book_table", "en_US")
	s.Equal(`the template "book_table" opens a WhatsApp Flow, which this tool cannot send: use another template`,
		s.refused(t, nil))
}

func (s *TemplateSuite) TestAButtonThatTakesAValueIsRefused() {
	t := s.utility(s.find(s.madeUp, "coupon", "en_US"))
	s.Equal(`the template "coupon" has a button of type "COPY_CODE", which this tool cannot send: use another template`,
		s.refused(t, nil))
}

func (s *TemplateSuite) TestAComponentThisPackageDoesNotKnowIsRefused() {
	t := s.utility(s.find(s.madeUp, "flash_sale", "en_US"))
	s.Equal(`the template "flash_sale" has a component of type "LIMITED_TIME_OFFER", which this tool cannot send: `+
		`use another template`, s.refused(t, nil))
}

// A variable in the footer has no key the model can give, so the template is refused before Meta
// is called. Defect caught: the footer sent without its value, which Meta refuses on every retry.
func (s *TemplateSuite) TestAFooterWithAVariableIsRefused() {
	t := s.oneComponent(`{"type":"BODY","text":"Hi {{1}}."},{"type":"FOOTER","text":"Ref {{1}}"}`)
	s.Equal(`the template "made_up" has a variable in its footer, which this tool cannot fill: use another template`,
		s.refused(t, map[string]string{"1": "Kanat"}))
}

// A named footer variable is refused as a positional one is. Defect caught: a check that looks
// only for {{1}}, so a footer with {{order_id}} is sent without its value.
func (s *TemplateSuite) TestAFooterWithANamedVariableIsRefused() {
	t := s.oneComponent(`{"type":"BODY","text":"Hi {{first_name}}."},{"type":"FOOTER","text":"Ref {{order_id}}"}`)
	s.Equal(`the template "made_up" has a variable in its footer, which this tool cannot fill: use another template`,
		s.refused(t, map[string]string{"first_name": "Kanat"}))
}

// A footer of fixed text takes no value. Defect caught: every footer refused.
func (s *TemplateSuite) TestAFooterOfFixedTextIsSentWithNoValue() {
	t := s.oneComponent(`{"type":"BODY","text":"Hi {{1}}."},{"type":"FOOTER","text":"Reply STOP to opt out"}`)
	s.Contains(s.sent(t, map[string]string{"1": "Kanat"}),
		`"components":[{"type":"body","parameters":[{"type":"text","text":"Kanat"}]}]`)
}

// withFooter is a made-up template with this body and a footer of fixed text, so the body has Meta's
// limit for a template with other components, 1024 characters.
func (s *TemplateSuite) withFooter(body string) Template {
	return s.oneComponent(`{"type":"BODY","text":"` + body + `"},{"type":"FOOTER","text":"Reply STOP to opt out"}`)
}

// "Hi " and "." are 4 characters, so a value of 1020 fills the body to Meta's limit of 1024.
func (s *TemplateSuite) TestABodyOf1024CharactersWithItsValueIsSent() {
	s.Contains(s.sent(s.withFooter("Hi {{1}}."), map[string]string{"1": strings.Repeat("a", 1020)}), strings.Repeat("a", 1020))
}

// Defect caught: a body over 1024 characters sent to Meta, whose refusal the model hears as a
// cause it cannot fix.
func (s *TemplateSuite) TestABodyOf1025CharactersIsRefusedNamingTheValue() {
	s.Equal(`the body of the template "made_up" is 1025 characters long with these values, more than the 1024 `+
		`WhatsApp allows: shorten {{1}}`, s.refused(s.withFooter("Hi {{1}}."), map[string]string{"1": strings.Repeat("a", 1021)}))
}

// Meta takes 32768 characters in a body that is the template's only component. Defect caught: a
// body-only template of 1025 characters refused, though Meta sends it.
func (s *TemplateSuite) TestABodyOnlyTemplateOf32768CharactersIsSent() {
	t := s.oneComponent(`{"type":"BODY","text":"Hi {{1}}."}`)
	s.Contains(s.sent(t, map[string]string{"1": strings.Repeat("a", 32764)}), strings.Repeat("a", 32764))
}

// Defect caught: a body-only template not checked at all.
func (s *TemplateSuite) TestABodyOnlyTemplateOf32769CharactersIsRefused() {
	t := s.oneComponent(`{"type":"BODY","text":"Hi {{1}}."}`)
	s.Equal(`the body of the template "made_up" is 32769 characters long with these values, more than the 32768 `+
		`WhatsApp allows: shorten {{1}}`, s.refused(t, map[string]string{"1": strings.Repeat("a", 32765)}))
}

// Meta counts characters, not bytes. Defect caught: a body of 1024 "é", 2048 bytes, refused.
func (s *TemplateSuite) TestTheBodyIsCountedInCharacters() {
	s.Contains(s.sent(s.withFooter("Hi {{1}}."), map[string]string{"1": strings.Repeat("é", 1020)}), strings.Repeat("é", 1020))
}

// A value fills each place its variable stands. Defect caught: a variable written twice counted
// once, so 1025 characters go to Meta.
func (s *TemplateSuite) TestAVariableWrittenTwiceCountsTwice() {
	s.Contains(s.refused(s.withFooter("{{1}} and {{1}}"), map[string]string{"1": strings.Repeat("a", 510)}),
		"is 1025 characters long")
}

// The refusal names the value that is most worth shortening. Defect caught: the first value
// named, which the model shortens to no effect.
func (s *TemplateSuite) TestTheLongestValueIsNamed() {
	s.Contains(s.refused(s.withFooter("{{1}} {{2}} {{3}}"),
		map[string]string{"1": "Kanat", "2": strings.Repeat("a", 1100), "3": "1234"}), "shorten {{2}}")
}

// The longest value is the one with the most characters. Defect caught: 600 "é" (1200 bytes)
// named before 700 "a".
func (s *TemplateSuite) TestTheLongestValueIsCountedInCharacters() {
	s.Contains(s.refused(s.withFooter("{{1}} {{2}}"),
		map[string]string{"1": strings.Repeat("é", 600), "2": strings.Repeat("a", 700)}), "shorten {{2}}")
}

// Of two values of the same length the first is named, so the refusal does not change between
// calls.
func (s *TemplateSuite) TestOfTwoLongestValuesTheFirstIsNamed() {
	s.Contains(s.refused(s.withFooter("{{1}} {{2}}"),
		map[string]string{"1": strings.Repeat("a", 600), "2": strings.Repeat("b", 600)}), "shorten {{1}}")
}

// Meta holds a header value to 60 characters, whatever the header's own text. "Order " makes the
// header 66 characters long. Defect caught: the header's text counted against the value, so the
// model is told to shorten a value Meta takes.
func (s *TemplateSuite) TestAHeaderValueOf60CharactersIsSent() {
	t := s.oneComponent(`{"type":"HEADER","format":"TEXT","text":"Order {{1}}"},{"type":"BODY","text":"Thanks."}`)
	s.Contains(s.sent(t, map[string]string{"header.1": strings.Repeat("a", 60)}), strings.Repeat("a", 60))
}

// Defect caught: a header value held to the body's limit, or not checked at all.
func (s *TemplateSuite) TestAHeaderValueOf61CharactersIsRefusedNamingIt() {
	t := s.oneComponent(`{"type":"HEADER","format":"TEXT","text":"Order {{1}}"},{"type":"BODY","text":"Thanks."}`)
	s.Equal(`the value of {{header.1}} for the template "made_up" is 61 characters long, more than the 60 `+
		`WhatsApp allows in a header: shorten it`, s.refused(t, map[string]string{"header.1": strings.Repeat("a", 61)}))
}

// A header value that fits does not end the check: the body is checked after it. Defect caught:
// a body over 1024 characters sent because the header before it fits.
func (s *TemplateSuite) TestABodyTooLongIsRefusedAfterAHeaderThatFits() {
	t := s.oneComponent(`{"type":"HEADER","format":"TEXT","text":"Order {{1}}"},{"type":"BODY","text":"Hi {{1}}."}`)
	s.Equal(`the body of the template "made_up" is 1025 characters long with these values, more than the 1024 `+
		`WhatsApp allows: shorten {{1}}`, s.refused(t, map[string]string{"header.1": "1234", "1": strings.Repeat("a", 1021)}))
}

// The body's own text is what Meta approved, so a body with no variable is never refused for its
// length. Defect caught: a template sent before this check, refused after it.
func (s *TemplateSuite) TestABodyWithNoVariableIsSentWhateverItsLength() {
	s.JSONEq(`{
		"messaging_product": "whatsapp",
		"recipient_type": "individual",
		"to": "15550001111",
		"type": "template",
		"template": {"name": "made_up", "language": {"code": "en_US"}}
	}`, s.sent(s.withFooter(strings.Repeat("a", 1100)), nil))
}

// A missing value is named before a long one, since the length is only known with every value.
func (s *TemplateSuite) TestAMissingValueIsNamedBeforeALongOne() {
	s.Equal(`the variables do not match the template "made_up": give a value for {{2}}`,
		s.refused(s.withFooter("{{1}} {{2}}"), map[string]string{"1": strings.Repeat("a", 1100)}))
}
