package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// sendTemplateTool is the name the model calls the WhatsApp template tool by.
const sendTemplateTool = "send_whatsapp_template"

// whatsAppConnector is the connector id of a WhatsApp line, and the delivery of a WhatsApp
// thread (Spec.ThreadDelivery).
const whatsAppConnector = "whatsapp"

// WhatsAppTemplates sends approved WhatsApp templates to the person of a thread channel. The
// channel bridge implements it (channelbridge.Bridge), and cmd/router hands it to the manager
// with SetWhatsAppTemplates, since session does not import channelbridge.
type WhatsAppTemplates interface {
	// TemplateConnection is the id of the thread channel's connection when that connection can
	// send templates, and empty when it cannot.
	TemplateConnection(ctx context.Context, customerID, channelID string) (string, error)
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

// templateRunner builds the runner of send_whatsapp_template for a session, and the tool, or nil
// when the session does not get it. A session gets it on a WhatsApp thread of one person when the
// config's whatsapp binding of the thread's connection lists templates, and that connection names
// its WhatsApp Business Account. A caller that declared a tool with this name keeps theirs.
func (m *Manager) templateRunner(ctx context.Context, spec Spec, offered []harness.Tool) (*templateRunner, []harness.Tool, error) {
	m.mu.Lock()
	templates := m.templates
	m.mu.Unlock()
	if templates == nil || spec.ThreadDelivery != whatsAppConnector || spec.ThreadChannel == "" ||
		slices.ContainsFunc(offered, func(tool harness.Tool) bool { return tool.Name == sendTemplateTool }) ||
		!slices.ContainsFunc(spec.ConnectorBindings, listsTemplates) {
		return nil, nil, nil
	}
	connection, err := templates.TemplateConnection(ctx, spec.CustomerID, spec.ThreadChannel)
	if err != nil || connection == "" {
		return nil, nil, err
	}
	index := slices.IndexFunc(spec.ConnectorBindings, func(binding store.ConnectorBinding) bool {
		return listsTemplates(binding) && binding.Connection.ConnectionID == connection
	})
	if index < 0 {
		return nil, nil, nil
	}
	allowed := spec.ConnectorBindings[index].Templates
	runner := &templateRunner{templates: templates, customerID: spec.CustomerID, channel: spec.ThreadChannel, allowed: allowed}
	return runner, []harness.Tool{templateTool(allowed)}, nil
}

// listsTemplates is whether a binding is a WhatsApp line's with templates the agent may send.
func listsTemplates(binding store.ConnectorBinding) bool {
	return binding.ConnectorID == whatsAppConnector && len(binding.Templates) > 0
}

// templateTool is send_whatsapp_template, offering the templates allowed on the line.
func templateTool(allowed []store.WhatsAppTemplate) harness.Tool {
	listed := make([]string, 0, len(allowed))
	for _, template := range allowed {
		listed = append(listed, fmt.Sprintf("%s (%s)", template.Name, template.Language))
	}
	return harness.Tool{
		Name: sendTemplateTool,
		Description: "Send the person on this WhatsApp thread an approved message template. WhatsApp delivers only a " +
			"template to a person who last wrote more than 24 hours ago. You can send only these templates, by name " +
			"and language: " + strings.Join(listed, ", ") + ". Give a value for each variable of the template: a body " +
			"variable under its number or name, such as \"1\" for {{1}} or \"first_name\" for {{first_name}}, and a " +
			"variable of a text header under header. and its number or name, such as \"header.1\".",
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

// templateRunner runs send_whatsapp_template through the channel bridge and passes every other
// call on.
type templateRunner struct {
	templates  WhatsAppTemplates
	customerID string
	// channel is the thread channel whose person the template goes to.
	channel string
	// allowed are the templates the line's binding lists.
	allowed []store.WhatsAppTemplate
	next    agent.ToolRunner
}

func (r *templateRunner) Run(ctx context.Context, call llm.ToolCall) ([]llm.ContentPart, error) {
	if call.Name != sendTemplateTool {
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
	if !slices.Contains(r.allowed, store.WhatsAppTemplate{Name: args.Name, Language: args.Language}) {
		return nil, harness.Correctable(errors.New("this template is not allowed on this line: send one of the templates " +
			"this tool lists, with its language"))
	}
	id, err := r.templates.SendTemplate(ctx, r.customerID, r.channel, args.Name, args.Language, args.Variables)
	if err != nil {
		return nil, err
	}
	return result(map[string]any{"sent": args.Name, "message_id": id}), nil
}
