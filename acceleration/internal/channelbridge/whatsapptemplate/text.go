package whatsapptemplate

// Meta allows at most 60 characters in a text header and 1024 in a body (templates/components,
// «Text header» and «Body»). The text comes from an answer we do not control, so it is cut to
// those limits before a model reads it. A send of a template with other components holds the body
// with its values to the same 1024 (tooLong).
const (
	maxHeaderText = 60
	maxBodyText   = 1024
)

// Approved is whether Meta sends the template now (approved).
func (t Template) Approved() bool {
	return t.Status == approved
}

// Text is the template's text header and body as Meta lists them, with their variables written
// as {{1}} or {{first_name}}, so a model can tell what each value is for. The header is empty
// when the template has none, or a media header, which Meta lists with no text.
func (t Template) Text() (header, body string) {
	for _, c := range t.Components {
		switch c.Type {
		case headerComponent:
			header = within(c.Text, maxHeaderText)
		case bodyComponent:
			body = within(c.Text, maxBodyText)
		}
	}
	return header, body
}
