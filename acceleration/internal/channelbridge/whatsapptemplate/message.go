package whatsapptemplate

import (
	"errors"
	"fmt"
)

// Message is the body of POST /{phone_number_id}/messages that sends a template
// (https://developers.facebook.com/documentation/business-messaging/whatsapp/templates/overview,
// «Parameter formats», and the utility templates page, «Send a utility template»).
type Message struct {
	MessagingProduct string          `json:"messaging_product"`
	RecipientType    string          `json:"recipient_type"`
	To               string          `json:"to"`
	Type             string          `json:"type"`
	Template         MessageTemplate `json:"template"`
}

// MessageTemplate names the template and holds its parameter values.
type MessageTemplate struct {
	Name     string   `json:"name"`
	Language Language `json:"language"`
	// Components is left out when the template has no parameters, as Meta's hello_world is sent.
	Components []Component `json:"components,omitempty"`
}

// Language is the template's language code, such as en_US.
type Language struct {
	Code string `json:"code"`
}

// Component holds the values of one header or body.
type Component struct {
	Type       string      `json:"type"`
	Parameters []Parameter `json:"parameters"`
}

// Parameter is one text value. ParameterName is set for a named parameter only: Meta matches a
// positional value by its place in the list.
type Parameter struct {
	Type          string `json:"type"`
	ParameterName string `json:"parameter_name,omitempty"`
	Text          string `json:"text"`
}

func (t Template) message(slots []slot, variables map[string]string, to string) Message {
	var components []Component
	for _, s := range slots {
		p := Parameter{Type: "text", Text: variables[s.key]}
		if !positional.MatchString(s.name) {
			p.ParameterName = s.name
		}
		if n := len(components); n > 0 && components[n-1].Type == s.component {
			components[n-1].Parameters = append(components[n-1].Parameters, p)
			continue
		}
		components = append(components, Component{Type: s.component, Parameters: []Parameter{p}})
	}
	return Message{
		MessagingProduct: "whatsapp",
		RecipientType:    "individual",
		To:               to,
		Type:             "template",
		Template:         MessageTemplate{Name: t.Name, Language: Language{Code: t.Language}, Components: components},
	}
}

// ErrUnconfirmed marks a send whose request went out with no answer that says what Meta did with
// it, such as a lost connection or a 2xx without a message id. Meta may have sent the template and
// billed it, so the caller must not send another one in its place.
var ErrUnconfirmed = errors.New("whatsapptemplate: no answer says whether Meta sent the template")

// Failure is what the model is told when Meta refuses to send a template.
type Failure struct {
	// Message says what went wrong and what to do. It never repeats Meta's own text.
	Message string
}

// sendNoMore is the next step for a code where any other template fails the same way.
const sendNoMore = "do not send another template"

// checkEachValue is the next step for a code that says a value is wrong.
const checkEachValue = "read the template again and check each value"

// SendFailure maps the code and error_subcode of Meta's error answer to a send
// ({"error": {"code": ..., "error_subcode": ...}}) to a Failure.
// Meta asks callers to handle errors by this code rather than the HTTP status. The codes and what
// they mean are on https://developers.facebook.com/documentation/business-messaging/whatsapp/support/error-codes.
func SendFailure(code, subcode int) Failure {
	if failure, ok := valueFailure(code, subcode); ok {
		return failure
	}
	return failure(code)
}

// ReadFailure maps the code of Meta's error answer to a read of the templates to a Failure. A read
// sends no value, so a code that SendFailure reads as a wrong value tells the model to stop here.
func ReadFailure(code int) Failure {
	return failure(code)
}

// valueFailure is the Failure of a code that says a value sent for the template is wrong or too
// long: the only codes the model can fix by sending other values.
func valueFailure(code, subcode int) (Failure, bool) {
	switch code {
	case 100, 131008, 131009:
		// Code 100 with error_subcode 33 is Graph's answer for an id the token cannot load: «Unsupported
		// get request. Object with ID ... does not exist, cannot be loaded due to missing permissions»
		// (conversation-routing/routing-roles, «Errors», gives the text; Meta's pages do not list the
		// subcode). The line's id or token is wrong, and no value fixes that.
		if code == 100 && subcode == 33 {
			return Failure{}, false
		}
		// "The request included one or more unsupported or misspelled parameters", "The request is
		// missing a required parameter" and "One or more parameter values are invalid"
		// (support/error-codes, «Other errors»). The router writes every other part of the request
		// the same way for each template, so the values are what the model can change.
		return Failure{Message: "WhatsApp refused a value sent for the template: " + checkEachValue}, true
	case 132005:
		// "Translated text is too long", and Meta's handling is "Check the WhatsApp Manager to verify
		// that your template has been translated" (support/error-codes, «Other errors»). Only the
		// business can fix a translation. The values are the one part the model can change, and Fill
		// checks them only against Meta's documented limits, so shorter values may still get through.
		return Failure{Message: "WhatsApp says the text of the template is too long with these values: " +
			"read the template again and shorten the values"}, true
	case 132012:
		// "Variable parameter values formatted incorrectly" (support/error-codes, «Other errors»).
		return Failure{Message: "WhatsApp says a value does not have the format the template needs: " + checkEachValue}, true
	case 132018:
		// "There's an issue with the parameters in your template": Meta says to review the errors and resend.
		return Failure{Message: "WhatsApp found an issue with the values sent for the template: " + checkEachValue}, true
	}
	return Failure{}, false
}

// failure is the Failure of a code that no value sent for the template causes.
func failure(code int) Failure {
	// «Authorization errors» (support/error-codes) lists 3, «Capability or permissions issue», and
	// 10 and 200-299, «Permission is either not granted or has been removed». «Other errors» lists
	// 131005 with the same words. Reading templates needs whatsapp_business_management, which a
	// token made only to send messages lacks. The router always sends a token, so Meta's 200 for a
	// request with no token does not come. Only the business can grant the permission, so a
	// different template fails the same way.
	if code == 3 || code == 10 || code == 131005 || code >= 200 && code <= 299 {
		return Failure{Message: "the access token of this WhatsApp line does not have a permission that WhatsApp needs " +
			"for templates: " + sendNoMore}
	}
	switch code {
	case 190:
		// "Your access token has expired" (support/error-codes, «Authorization errors»). Only the
		// business can give the line a new token, so a different template fails the same way.
		return Failure{Message: "the access token of this WhatsApp line has expired: " + sendNoMore}
	case 131047:
		// More than 24 hours have passed since the recipient last replied.
		return Failure{Message: "WhatsApp refused the message because the person last wrote more than 24 hours ago: " +
			"send an approved template instead"}
	case 132000:
		// The number of values did not match the template's parameters. Fill checked them, so the template most
		// likely changed on Meta after it was read.
		return Failure{Message: "WhatsApp says the number of variables does not match the template: read the template again, " +
			"then send a value for each of its variables"}
	case 132001:
		// The template does not exist in this language or is not approved.
		return Failure{Message: "the template does not exist on WhatsApp in this language or is not approved: " +
			"use another template"}
	case 132015:
		// The template is paused for low quality until it is edited and approved again.
		return Failure{Message: "the template is paused on WhatsApp because of its low quality: use another template"}
	case 132016:
		// The template was paused too many times and is disabled for good.
		return Failure{Message: "the template is disabled on WhatsApp for good because of its low quality: " +
			"use another template"}
	case 131026:
		// Meta lists reasons on the recipient's side: not a WhatsApp number, terms not accepted, an old app.
		return Failure{Message: "WhatsApp could not deliver the message to this person: ask them another way to check " +
			"that they can use WhatsApp and have its latest version"}
	case 368, 131031:
		// The WhatsApp Business Account is restricted or disabled for breaking a platform policy
		// (support/error-codes, «Integrity errors»). Every later send is refused too.
		return Failure{Message: "WhatsApp has restricted this WhatsApp Business Account for breaking one of its " +
			"policies: " + sendNoMore}
	case 131042:
		// "There was an error related to your payment method" (support/error-codes, «Other errors»).
		// Only the account's owner can fix it, so a different template fails the same way.
		return Failure{Message: "WhatsApp refused the template because of a problem with the payment method of this " +
			"WhatsApp Business Account: " + sendNoMore}
	case 131048:
		// The phone number is restricted because too many of its messages were blocked or flagged as spam
		// (support/error-codes, «Throttling errors»).
		return Failure{Message: "WhatsApp limits how many messages this phone number may send, because too many of " +
			"them were blocked or flagged as spam: " + sendNoMore}
	case 132007:
		// "Template content violates a WhatsApp policy" (support/error-codes, «Other errors»).
		return Failure{Message: "WhatsApp says the content of the template breaks one of its policies: " + sendNoMore}
	case 2, 4, 80007, 130429, 131056, 131000, 131016:
		// Rate limits, an unknown error and a service that is down for a while (2 is a temporary downtime). Meta says to try again later for
		// all of them.
		return Failure{Message: "WhatsApp could not send the template now: try again in a few minutes"}
	}
	// Meta documents more codes than this package maps. A different template may fail for the same reason, so
	// the model is told to stop.
	return Failure{Message: fmt.Sprintf("WhatsApp refused the template with error code %d, and the cause is not known: %s",
		code, sendNoMore)}
}
