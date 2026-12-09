package whatsapptemplate

import "strings"

// The model reads the text header and the body of the test account's order confirmation as Meta
// lists them, variables included. Defect caught: a text the model never sees, so it cannot tell
// what {{1}}, {{2}} and {{3}} are for.
func (s *TemplateSuite) TestTheTextIsTheHeaderAndTheBodyWithTheirVariables() {
	header, body := s.find(s.testWABA, "jaspers_market_order_confirmation_v1", "en_US").Text()

	s.Equal("Order confirmed", header)
	s.Equal("Hi {{1}},\n\nThank you for your purchase! Your order number is {{2}}.\n\nWe'll start getting your farm fresh "+
		"groceries ready to ship.\n\nEstimated delivery:  {{3}}.\n\nWe will let you know when your order ships.", body)
}

// A named header variable is shown as Meta writes it. Defect caught: a header read only for
// positional variables.
func (s *TemplateSuite) TestANamedHeaderIsShownWithItsName() {
	header, body := s.find(s.madeUp, "order_update", "en_US").Text()

	s.Equal("Hello {{first_name}}", header)
	s.Equal("Your order {{order_number}} ships on {{ship_date}}.", body)
}

// A media header has no text, so only the body is shown. Defect caught: a video header shown as
// an empty or made-up text.
func (s *TemplateSuite) TestAMediaHeaderHasNoText() {
	header, body := s.find(s.madeUp, "video_welcome", "en_US").Text()

	s.Empty(header)
	s.Equal("Welcome to the store, {{1}}!", body)
}

// A template with no components, such as one only named, has no text. Defect caught: a text
// built from nothing.
func (s *TemplateSuite) TestATemplateWithNoComponentsHasNoText() {
	header, body := Template{Name: "hello_world", Language: "en_US"}.Text()

	s.Empty(header)
	s.Empty(body)
}

// A header or body longer than Meta allows is cut to Meta's limit, so an answer we do not control
// cannot fill the model's context. Defect caught: no bound, or the header's bound applied to the
// body.
func (s *TemplateSuite) TestATextLongerThanMetaAllowsIsCut() {
	long := Template{Components: []component{
		{Type: "HEADER", Format: "TEXT", Text: strings.Repeat("h", 61)},
		{Type: "BODY", Text: strings.Repeat("é", 1025)},
	}}

	header, body := long.Text()

	s.Equal(strings.Repeat("h", 60), header)
	s.Equal(strings.Repeat("é", 1024), body)

	header, body = Template{Components: []component{
		{Type: "HEADER", Format: "TEXT", Text: strings.Repeat("h", 60)},
		{Type: "BODY", Text: strings.Repeat("b", 1024)},
	}}.Text()
	s.Len(header, 60, "a header at Meta's limit is whole")
	s.Len(body, 1024, "a body at Meta's limit is whole")
}

// Only an approved template is one Meta sends now. Defect caught: a paused template taken as
// approved, so the bridge keeps it.
func (s *TemplateSuite) TestOnlyAnApprovedTemplateIsApproved() {
	s.True(s.find(s.testWABA, "hello_world", "en_US").Approved())
	s.False(s.find(s.madeUp, "order_paused", "en_US").Approved())
}
