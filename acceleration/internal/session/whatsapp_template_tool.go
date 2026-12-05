package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge/whatsapptemplate"
	persistent "github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// SendTemplateTool is the name the model calls the WhatsApp template tool by.
const SendTemplateTool = "send_whatsapp_template"

// WhatsAppTemplates sends approved WhatsApp templates to the person of a thread channel. The
// channel bridge implements it (channelbridge.Bridge), and cmd/router hands it to the manager
// with SetWhatsAppTemplates, since session does not import channelbridge.
type WhatsAppTemplates interface {
	// Templates are the templates an agent with bindings may send on the thread channel, and
	// none when its line cannot send templates. A template Meta could not be read for has only
	// its name and language.
	Templates(ctx context.Context, customerID, channelID string, bindings []store.ConnectorBinding) ([]whatsapptemplate.Template, error)
	// SendTemplate sends the template called name in language, filled with variables, and
	// returns Meta's id for the message. An error the model can act on is harness.Correctable.
	SendTemplate(ctx context.Context, customerID, channelID, name, language string, variables map[string]string) (string, error)
}

// SetWhatsAppTemplates hands the manager what sends WhatsApp templates. Sessions opened from now
// on offer send_whatsapp_template where their line allows it.
func (m *Manager) SetWhatsAppTemplates(templates WhatsAppTemplates) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.templates = templates
}

// templateRunner returns the runner and the tool for send_whatsapp_template, or nil when this
// session does not get the tool. A session gets it on a WhatsApp thread with one person, when its
// line can send templates (WhatsAppTemplates.Templates). A tool the caller declared with the same
// name wins. conv is the session's conversation, which the runner tells of each template it sends.
func (m *Manager) templateRunner(ctx context.Context, spec Spec, offered []harness.Tool, conv *persistent.Conversation) (*templateRunner, []harness.Tool, error) {
	m.mu.Lock()
	templates := m.templates
	m.mu.Unlock()
	// ThreadDelivery holds the connector id of the thread (see api.personalThreads), so the check
	// below passes only on a WhatsApp thread.
	// A session without a conversation has nowhere to record a template it sent, so nothing would
	// stop a turn from sending one template after another.
	if templates == nil || conv == nil || spec.ThreadDelivery != store.WhatsAppConnector || spec.ThreadChannel == "" ||
		slices.ContainsFunc(offered, func(tool harness.Tool) bool { return tool.Name == SendTemplateTool }) {
		return nil, nil, nil
	}
	allowed, err := templates.Templates(ctx, spec.CustomerID, spec.ThreadChannel, spec.ConnectorBindings)
	if err != nil || len(allowed) == 0 {
		return nil, nil, err
	}
	runner := &templateRunner{templates: templates, customerID: spec.CustomerID, channel: spec.ThreadChannel, allowed: allowed, conversation: conv}
	return runner, []harness.Tool{templateTool(allowed)}, nil
}

// templateTool is send_whatsapp_template, offering the templates allowed on the line. It lists the
// text of each one, so the model knows what each variable is for.
func templateTool(allowed []whatsapptemplate.Template) harness.Tool {
	listed := make([]string, 0, len(allowed))
	for _, template := range allowed {
		listed = append(listed, "\n- "+listing(template))
	}
	return harness.Tool{
		Name: SendTemplateTool,
		Description: "Send the person on this WhatsApp thread an approved message template. WhatsApp delivers only a " +
			"template to a person who last wrote more than 24 hours ago. You can send only these templates, by name " +
			"and language. The text of a template follows its name, so you can see what each variable is for:" +
			strings.Join(listed, "") + "\nGive a value for each variable of the template: a body variable under its " +
			"number or name, such as \"1\" for {{1}} or \"first_name\" for {{first_name}}. Name a variable of a text header " +
			"\"header.\" followed by its number or name, such as \"header.1\".",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":     map[string]any{"type": "string", "description": "The template's name, as listed."},
				"language": map[string]any{"type": "string", "description": "The template's language code, as listed, such as en_US."},
				"variables": map[string]any{
					"type":                 "object",
					"additionalProperties": map[string]any{"type": "string"},
					"description":          "The value of each variable, such as {\"1\": \"Sam\", \"header.1\": \"Spring sale\"}.",
				},
			},
			"required": []string{"name", "language"},
		},
	}
}

// listing is how the tool lists one template: its name and language, then its header and body
// when Meta's text of it could be read.
func listing(template whatsapptemplate.Template) string {
	line := fmt.Sprintf("%s (%s)", template.Name, template.Language)
	header, body := template.Text()
	if header != "" {
		line += fmt.Sprintf(", header %q", header)
	}
	if body != "" {
		line += fmt.Sprintf(", body %q", body)
	}
	return line
}

// templateRunner runs send_whatsapp_template through the channel bridge and passes every other
// call on.
type templateRunner struct {
	templates  WhatsAppTemplates
	customerID string
	// channel is the thread channel whose person the template goes to.
	channel string
	// allowed are the templates the line's binding lists.
	allowed []whatsapptemplate.Template
	// conversation is told of each template before its send and after it. A scheduled delivery
	// uses it to know its turn reached the person (persistent.Conversation.MarkTemplateSent), or
	// may have (persistent.Conversation.MarkTemplateUnconfirmed), and the runner uses it to send
	// only one template per turn.
	conversation *persistent.Conversation
	// sending is held from the check of the mark to the mark itself, since the calls of one
	// round run at the same time and would all pass the check before the first one is marked.
	sending sync.Mutex
	next    agent.ToolRunner
}

// settle returns once no template is being sent. It has no context of its own: the wait ends when
// the send does. A send reads the template (up to 10 requests, metagraph's maxPages) and then posts it,
// and each request is bounded by sendTimeout (20 s, channelbridge), so the longest wait is 11 x 20 s,
// 220 s. That can outlast the thread's turn lease (threadTurnLease, 2m30s).
func (r *templateRunner) settle() {
	r.sending.Lock()
	defer r.sending.Unlock()
}

func (r *templateRunner) Run(ctx context.Context, call llm.ToolCall) ([]llm.ContentPart, error) {
	if call.Name != SendTemplateTool {
		return r.next.Run(ctx, call)
	}
	var args struct {
		Name      string            `json:"name"`
		Language  string            `json:"language"`
		Variables map[string]string `json:"variables"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return nil, harness.Correctable(errors.New("the arguments are not JSON with name, language and variables as strings: send them again"))
	}
	if !slices.ContainsFunc(r.allowed, func(template whatsapptemplate.Template) bool {
		return template.Name == args.Name && template.Language == args.Language
	}) {
		return nil, harness.Correctable(errors.New("this template is not allowed on this line: send one of the templates " +
			"this tool lists, with its language"))
	}
	// Meta bills every template. A person who asks again, or an instruction inside a tool result,
	// must not make the model send the same template many times in one turn.
	r.sending.Lock()
	defer r.sending.Unlock()
	reply, may := r.conversation.MaySendTemplate()
	if !may {
		return nil, harness.Correctable(errors.New("this turn can send no more templates: do not try again until the person writes"))
	}
	// The mark is in Stream before the send, because a router that stops after Meta took the
	// template would otherwise leave no trace of it, and a retried scheduled run would send another.
	if err := r.conversation.MarkTemplateUnconfirmed(reply); err != nil {
		return nil, err
	}
	id, err := r.templates.SendTemplate(ctx, r.customerID, r.channel, args.Name, args.Language, args.Variables)
	// Meta may have sent and billed this template though no answer says so, so the mark stays and
	// the turn sends no other one.
	if errors.Is(err, whatsapptemplate.ErrUnconfirmed) {
		return nil, err
	}
	if err != nil {
		r.conversation.MarkTemplateNotSent(reply)
		return nil, err
	}
	r.conversation.MarkTemplateSent(reply)
	return result(map[string]any{"sent": args.Name, "message_id": id}), nil
}
