// Package whatsapptemplate fills an approved WhatsApp message template with an agent's variables
// and builds the body Meta's Cloud API sends it with. It makes no request itself.
package whatsapptemplate

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// Template is one message template as Meta's message_templates answers it
// (https://developers.facebook.com/documentation/business-messaging/whatsapp/reference/whatsapp-business-account/message-template-api).
type Template struct {
	Name     string `json:"name"`
	Language string `json:"language"`
	// Status is one of Meta's template statuses; only APPROVED can be sent.
	Status string `json:"status"`
	// Category is MARKETING, UTILITY or AUTHENTICATION (templates/template-categorization); only UTILITY is sent.
	Category   string      `json:"category"`
	Components []component `json:"components"`
}

// component is a HEADER, BODY, FOOTER, BUTTONS or CAROUSEL of a template
// (https://developers.facebook.com/documentation/business-messaging/whatsapp/templates/components).
type component struct {
	Type    string   `json:"type"`
	Format  string   `json:"format"`
	Text    string   `json:"text"`
	Buttons []button `json:"buttons"`
}

// headerComponent and bodyComponent are the types of the two components that hold a template's
// text (templates/components).
const (
	headerComponent = "HEADER"
	bodyComponent   = "BODY"
)

type button struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// Refusal is a template the router does not send. Its message is written for the model and says
// what to change.
type Refusal struct{ message string }

func (r *Refusal) Error() string { return r.message }

func refuse(format string, args ...any) *Refusal {
	return &Refusal{message: fmt.Sprintf(format, args...)}
}

// approved is the only status Meta sends a template in: "Templates must have a status of APPROVED
// before they can be sent in template messages"
// (https://developers.facebook.com/documentation/business-messaging/whatsapp/templates/overview).
const approved = "APPROVED"

// utility is the only category the router sends, because Meta reports a refusal of a marketing template
// only in a status webhook, which the router does not read (templates/marketing-templates; the pages are
// under https://developers.facebook.com/documentation/business-messaging/whatsapp/).
const utility = "UTILITY"

// marketing is the category of a template that promotes something (templates/template-categorization).
const marketing = "MARKETING"

// headerKey prefixes the variable of a text header, since a positional header and the body both
// number their parameters from {{1}}. A named parameter has only lowercase letters and
// underscores (templates overview, «Named parameters»), so the dot cannot clash with a body name.
const headerKey = "header."

// placeholder is a parameter in a header or body text: {{1}} when positional, {{first_name}}
// when named (templates overview, «Parameter formats»).
var placeholder = regexp.MustCompile(`\{\{([a-z0-9_]+)\}\}`)

// positional is a parameter Meta takes by its place in the text, with no parameter_name.
var positional = regexp.MustCompile(`^[0-9]+$`)

// Find returns the template called name in language from Meta's answer to
// GET /{waba_id}/message_templates, which lists templates under data.
func Find(answer []byte, name, language string) (Template, error) {
	var list struct {
		Data []Template `json:"data"`
	}
	if err := json.Unmarshal(answer, &list); err != nil {
		return Template{}, stack.Wrap(fmt.Errorf("whatsapptemplate: read message_templates answer: %w", err))
	}
	for _, t := range list.Data {
		if t.Name == name && t.Language == language {
			return t, nil
		}
	}
	return Template{}, stack.Wrap(refuse("the template %q in language %q does not exist on this WhatsApp account: "+
		"check its name and language", quote.Value(name), quote.Value(language)))
}

// slot is one parameter the template needs: the key the agent gives its value under, and the
// component Meta takes it in.
type slot struct {
	key       string
	component string
	name      string
}

// Fill checks variables against the template and returns the message that sends it to the
// person's WhatsApp number. A body variable is keyed by its name ("1", "first_name"), the
// variable of a text header by "header." and its name ("header.1"). It refuses a template that is
// not approved and one that is not a utility template.
func (t Template) Fill(variables map[string]string, to string) (Message, error) {
	if !t.Approved() {
		return Message{}, stack.Wrap(refuse("the template %q has the status %q and cannot be sent: use an approved template",
			t.Name, t.Status))
	}
	if t.Category != utility {
		return Message{}, stack.Wrap(t.notUtility())
	}
	slots, refusal := t.slots()
	if refusal != nil {
		return Message{}, stack.Wrap(refusal)
	}
	if refusal := t.check(slots, variables); refusal != nil {
		return Message{}, stack.Wrap(refusal)
	}
	if refusal := t.tooLong(variables); refusal != nil {
		return Message{}, stack.Wrap(refusal)
	}
	return t.message(slots, variables, to), nil
}

// useUtility is the next step the model gets when a template is refused for its category.
const useUtility = "use a utility template"

// notUtility refuses a template that is not a utility one. Any category but UTILITY is refused,
// including one Meta adds later, so a category this package does not know is never sent.
func (t Template) notUtility() *Refusal {
	if t.Category == marketing {
		return refuse("the template %q is a marketing template: "+useUtility, t.Name)
	}
	return refuse("the template %q is in the category %q: "+useUtility, t.Name, t.Category)
}

// slots lists the template's parameters in the order Meta takes them, or refuses a template that
// needs more than text: Meta's send body would need a media id, a URL part, a flow or a card.
func (t Template) slots() ([]slot, *Refusal) {
	var slots []slot
	for _, c := range t.Components {
		switch c.Type {
		case headerComponent:
			// A media header (IMAGE, VIDEO, GIF, DOCUMENT) or a LOCATION header takes a media id or a
			// place in the send body (templates/components, «Media header», «Location header»).
			if c.Format != "TEXT" {
				return nil, refuse("the template %q has a header of type %q, and only a text header can be sent: "+
					"use another template", t.Name, c.Format)
			}
			slots = append(slots, textSlots("header", headerKey, c.Text)...)
		case bodyComponent:
			slots = append(slots, textSlots("body", "", c.Text)...)
		case "FOOTER":
			// Meta's components page calls a footer text only, and its utility templates page says a
			// footer supports variables. This tool has no key for a footer variable, so such a footer
			// is refused rather than sent without its value.
			if holdsVariable(c.Text) {
				return nil, refuse("the template %q has a variable in its footer, which this tool cannot fill: "+
					"use another template", t.Name)
			}
		case "BUTTONS":
			if refusal := t.buttons(c.Buttons); refusal != nil {
				return nil, refusal
			}
		case "CAROUSEL":
			return nil, refuse("the template %q is a carousel, which this tool cannot send: use another template", t.Name)
		default:
			return nil, refuse("the template %q has a component of type %q, which this tool cannot send: "+
				"use another template", t.Name, c.Type)
		}
	}
	return slots, nil
}

// buttons refuses a button that takes a value in the send body. A URL button with a fixed URL,
// a phone number button and a quick reply button take none: Meta's utility template example has
// all three and sends only the header and the body
// (https://developers.facebook.com/documentation/business-messaging/whatsapp/templates/utility-templates/utility-templates).
func (t Template) buttons(buttons []button) *Refusal {
	for _, b := range buttons {
		switch b.Type {
		case "URL":
			if holdsVariable(b.URL) {
				return refuse("the template %q has a URL button with a variable, which this tool cannot fill: "+
					"use another template", t.Name)
			}
		case "PHONE_NUMBER", "QUICK_REPLY":
		case "FLOW":
			return refuse("the template %q opens a WhatsApp Flow, which this tool cannot send: use another template", t.Name)
		default:
			// COPY_CODE, OTP, CATALOG and MPM buttons take a value when sent, and a type Meta adds
			// later may too, so any other button is refused rather than sent without it.
			return refuse("the template %q has a button of type %q, which this tool cannot send: use another template",
				t.Name, b.Type)
		}
	}
	return nil
}

// textSlots lists the parameters of a header or body text in the order Meta takes their values.
// A variable that appears twice in the text is one parameter, listed once.
// Positional parameters go by their number. Meta says they «must be ordered array index numbers,
// starting from 1», and that real values «must appear in the order in which their corresponding
// placeholders appear in the component text string» (templates overview, «Parameter formats»).
// Review rejects a template whose «variable parameters are not sequential» (templates/template-review),
// so in an approved template both orders are the same. Sending by number keeps {{2}} second.
// Named parameters carry their parameter_name, and Meta takes them «in any order» (templates
// overview, «Parameter formats»), so they keep the order of the text.
func textSlots(component, prefix, text string) []slot {
	var slots []slot
	seen := map[string]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		slots = append(slots, slot{key: prefix + m[1], component: component, name: m[1]})
	}
	slices.SortStableFunc(slots, byNumber)
	return slots
}

// byNumber orders positional parameters by their number, before any named one. Named ones keep
// their order. A template has one parameter format, so a text should hold only one kind.
func byNumber(a, b slot) int {
	aNumbered, bNumbered := positional.MatchString(a.name), positional.MatchString(b.name)
	switch {
	case aNumbered && bNumbered:
		// The numbers are compared as digit strings, so a number too long for an int still sorts.
		// A longer one is larger, since array index numbers have no leading zeros.
		return cmp.Or(cmp.Compare(len(a.name), len(b.name)), strings.Compare(a.name, b.name))
	case aNumbered:
		return -1
	case bNumbered:
		return 1
	}
	return 0
}

// check refuses variables that do not match the template's parameters, naming each one to give and
// each one to remove, so Meta never answers 132000 for a missing value.
func (t Template) check(slots []slot, variables map[string]string) *Refusal {
	var missing, extra []string
	needed := map[string]bool{}
	for _, s := range slots {
		needed[s.key] = true
		if variables[s.key] == "" {
			missing = append(missing, braced(s.key))
		}
	}
	for key := range variables {
		if !needed[key] {
			extra = append(extra, braced(key))
		}
	}
	slices.Sort(extra)
	switch {
	case len(missing) > 0 && len(extra) > 0:
		return refuse("the variables do not match the template %q: give a value for %s and remove %s",
			t.Name, strings.Join(missing, ", "), strings.Join(extra, ", "))
	case len(missing) > 0:
		return refuse("the variables do not match the template %q: give a value for %s", t.Name, strings.Join(missing, ", "))
	case len(extra) > 0:
		return refuse("the variables do not match the template %q: remove %s", t.Name, strings.Join(extra, ", "))
	}
	return nil
}

// Meta's Parameter object limits the text of a value: «For the header component type: 60
// characters. For the body component type: 1024 characters if other component types are included,
// 32768 characters if body is the only component type included» (Cloud API reference, messages,
// «Parameter object», https://developers.facebook.com/docs/whatsapp/cloud-api/reference/messages,
// archived at https://web.archive.org/web/20241125004724/https://developers.facebook.com/docs/whatsapp/cloud-api/reference/messages).
const (
	maxHeaderValue = 60
	maxBodyOnly    = 32768
)

// tooLong refuses a header value longer than 60 characters, and a body longer than Meta takes with
// its values, since Meta counts each value against the body (templates/marketing-templates/media-card-carousel-templates).
// A text with no variable is never refused here, since Meta approved it.
func (t Template) tooLong(variables map[string]string) *Refusal {
	bodyLimit := maxBodyOnly
	if slices.ContainsFunc(t.Components, func(c component) bool { return c.Type != bodyComponent }) {
		bodyLimit = maxBodyText
	}
	for _, c := range t.Components {
		switch c.Type {
		case headerComponent:
			for _, s := range textSlots(headerComponent, headerKey, c.Text) {
				if n := utf8.RuneCountInString(variables[s.key]); n > maxHeaderValue {
					return refuse("the value of %s for the template %q is %d characters long, more than the %d "+
						"WhatsApp allows in a header: shorten it", braced(s.key), t.Name, n, maxHeaderValue)
				}
			}
		case bodyComponent:
			if refusal := t.bodyTooLong(c.Text, variables, bodyLimit); refusal != nil {
				return refusal
			}
		}
	}
	return nil
}

// bodyTooLong refuses a body that is longer than limit with its values, naming the longest value.
func (t Template) bodyTooLong(text string, variables map[string]string, limit int) *Refusal {
	longest, longestLength := "", -1
	filled := placeholder.ReplaceAllStringFunc(text, func(p string) string {
		key := placeholder.FindStringSubmatch(p)[1]
		if n := utf8.RuneCountInString(variables[key]); n > longestLength {
			longest, longestLength = key, n
		}
		return variables[key]
	})
	if longest == "" {
		return nil
	}
	if n := utf8.RuneCountInString(filled); n > limit {
		return refuse("the body of the template %q is %d characters long with these values, more than the %d "+
			"WhatsApp allows: shorten %s", t.Name, n, limit, braced(longest))
	}
	return nil
}

// holdsVariable reports whether a footer or a button URL has a variable. This tool has no key for one there.
func holdsVariable(text string) bool {
	return strings.Contains(text, "{{")
}

func braced(key string) string {
	return "{{" + quote.Value(key) + "}}"
}

// within shortens value to limit characters.
func within(value string, limit int) string {
	if runes := []rune(value); len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}
