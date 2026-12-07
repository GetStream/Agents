package channelbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge/whatsapptemplate"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/dlc"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/metagraph"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// WABAInput is the whatsapp.yaml input that names the WhatsApp Business Account (WABA) a
// connection's number belongs to. The account holds the number's message templates.
const WABAInput = "waba_id"

// templateFields are the template fields whatsapptemplate.Find reads.
const templateFields = "name,language,status,category,components"

// describeTimeout bounds reading the text of a line's templates when a session opens. The person
// waits for the reply meanwhile. Three seconds is our choice: past it the tool lists the templates
// it has not read by name only, and a send reads its template itself.
const describeTimeout = 3 * time.Second

// errMetaTooSlow is the cause of a description's context once describeTimeout has run out. The
// cache keeps a read that failed with it, so the next sessions of the line do not wait as long.
var errMetaTooSlow = errors.New("channelbridge: Meta did not answer the template reads in time")

// Templates are the approved templates an agent may send to the person of a thread channel. They
// are the ones its whatsapp binding of the thread's connection lists, and only when that connection
// names its WhatsApp Business Account (waba_id); on any other thread there are none. The session
// offers send_whatsapp_template with them, and Reachable lets a scheduled turn past WhatsApp's
// 24-hour window run only when there are some. Each comes with its text as Meta lists it; one Meta
// did not answer for has only its name and language.
func (b *Bridge) Templates(ctx context.Context, customerID, channelID string, bindings []store.ConnectorBinding) ([]whatsapptemplate.Template, error) {
	// Most configs list no template, so the store is read only for one that does.
	if !slices.ContainsFunc(bindings, listsTemplates) {
		return nil, nil
	}
	thread, err := b.customersThread(ctx, customerID, channelID)
	if err != nil || thread.ConnectorID != store.WhatsAppConnector {
		return nil, err
	}
	connection, err := b.store.ConnectorConnections.Get(ctx, thread.CustomerID, thread.ConnectionID)
	if err != nil {
		return nil, err
	}
	return b.described(ctx, thread, connection, lineTemplates(connection, bindings)), nil
}

// described reads each listed template from Meta, through the cache, within describeTimeout. A
// template Meta did not answer for keeps only its name and language, so the tool still offers it.
func (b *Bridge) described(ctx context.Context, thread store.ChannelThread, connection store.ConnectorConnection,
	listed []store.WhatsAppTemplate) []whatsapptemplate.Template {
	if len(listed) == 0 {
		return nil
	}
	templates := make([]whatsapptemplate.Template, len(listed))
	for i, template := range listed {
		templates[i] = whatsapptemplate.Template{Name: template.Name, Language: template.Language}
	}
	if unread, err := b.readText(ctx, thread, connection, templates); err != nil && b.templateCache.warnDue("describe", thread.CustomerID) {
		b.logger.Warn("could not read the text of WhatsApp templates", "app_id", thread.CustomerID,
			"connection", connection.ID, "channel", thread.ChannelID, "unread", unread, "error", err)
	}
	return templates
}

// readText reads each of templates, which hold only a name and a language, from Meta and replaces
// it with what Meta lists. It returns how many it could not read, and the last error. The reads
// run at the same time, so one slow read does not use up the time of the others. A binding lists
// at most 32 templates (api.WhatsAppTemplate's maxItems), so at most 32 reads run for one session.
func (b *Bridge) readText(ctx context.Context, thread store.ChannelThread, connection store.ConnectorConnection,
	templates []whatsapptemplate.Template) (int, error) {
	scheme, found := b.schemes[connection.AuthScheme]
	if !found {
		return len(templates), stack.Wrap(fmt.Errorf("%w: %q", store.ErrUnregisteredScheme, connection.AuthScheme))
	}
	ctx, cancel := context.WithTimeoutCause(ctx, describeTimeout, errMetaTooSlow)
	defer cancel()
	line := b.graphOf(connection, scheme)
	// A read that panics never sets its place in failures, so each starts as unread.
	failures := make([]error, len(templates))
	for i := range failures {
		failures[i] = errUnread
	}
	var reads sync.WaitGroup
	for i, template := range templates {
		key := templateKey{connection: line.ref, waba: connection.Inputs[WABAInput], name: template.Name, language: template.Language}
		reads.Add(1)
		// A panic in a bare goroutine would stop the whole router, so goroutine.Go recovers it.
		goroutine.Go(ctx, func() {
			defer reads.Done()
			read, err := b.template(ctx, line, thread, key)
			failures[i] = err
			if err == nil {
				templates[i] = read
			}
		})
	}
	reads.Wait()
	var unread int
	var failure error
	for _, err := range failures {
		if err != nil {
			unread, failure = unread+1, err
		}
	}
	return unread, failure
}

// errUnread is the failure of a read that ended without an answer, because it panicked.
var errUnread = errors.New("channelbridge: a template read ended without an answer")

// template returns the template under key from the cache, or reads it from Meta and keeps it.
// Sessions that ask for the same template at the same time share one read (templateCache.read).
func (b *Bridge) template(ctx context.Context, line graph, thread store.ChannelThread, key templateKey) (whatsapptemplate.Template, error) {
	return b.templateCache.read(ctx, key, func() (whatsapptemplate.Template, error) {
		return b.readTemplate(ctx, line, thread, key.waba, key.name, key.language, true)
	})
}

// sendsTemplates is whether a connection can send templates: Meta reads them from the WhatsApp
// Business Account its waba_id names, so a connection without one has none.
func sendsTemplates(connection store.ConnectorConnection) bool {
	return connection.Inputs[WABAInput] != ""
}

// lineTemplates are the templates bindings let an agent send through connection (Templates).
func lineTemplates(connection store.ConnectorConnection, bindings []store.ConnectorBinding) []store.WhatsAppTemplate {
	if !sendsTemplates(connection) {
		return nil
	}
	for _, binding := range bindings {
		if listsTemplates(binding) && binding.Connection.ConnectionID == connection.ID {
			return binding.Templates
		}
	}
	return nil
}

// listsTemplates is whether a binding is a WhatsApp line's with templates the agent may send.
func listsTemplates(binding store.ConnectorBinding) bool {
	return binding.ConnectorID == store.WhatsAppConnector && len(binding.Templates) > 0
}

// SendTemplate sends an approved WhatsApp template to the person on a thread channel and returns
// the id Meta gave the message. It reads the template from Meta by name and language and fills it
// with variables (whatsapptemplate). It does not check Meta's 24-hour window, because WhatsApp
// delivers a template after it. It does pass the checks a reply passes (refusesReply), so a person
// who opted out gets nothing. A refusal the model can act on is a harness.Correctable; Meta's own
// error text goes only to the log.
func (b *Bridge) SendTemplate(ctx context.Context, customerID, channelID, name, language string, variables map[string]string) (string, error) {
	thread, err := b.customersThread(ctx, customerID, channelID)
	if err != nil {
		return "", err
	}
	if thread.ConnectorID != store.WhatsAppConnector {
		return "", stack.Wrap(fmt.Errorf("channelbridge: %s is a %s thread, not a WhatsApp one", channelID, thread.ConnectorID))
	}
	if err := b.refusesReply(ctx, thread); err != nil {
		return "", templateHeldBack(err)
	}
	out, err := b.connectionOf(ctx, thread)
	if err != nil {
		return "", err
	}
	connection := out.connection
	waba := connection.Inputs[WABAInput]
	if !sendsTemplates(connection) {
		return "", stack.Wrap(fmt.Errorf("channelbridge: connection %s has no %s to read templates from", connection.ID, WABAInput))
	}
	line := b.graphOf(connection, out.scheme)
	// The send reads the template from Meta, never from the cache, because Meta still sends a
	// template it moved to MARKETING after the tool's description read it. The answer refreshes the
	// cache, so the next description reads nothing.
	template, err := b.readTemplate(ctx, line, thread, waba, name, language, false)
	if err != nil {
		return "", err
	}
	b.templateCache.put(templateKey{connection: line.ref, waba: waba, name: name, language: language}, template, nil)
	to, err := b.replyTo(ctx, thread)
	if err != nil {
		return "", err
	}
	message, err := template.Fill(variables, to)
	if err != nil {
		return "", correctable(err)
	}
	// The template goes where the manifest posts a reply, POST /{phone_number_id}/messages; only
	// the body differs.
	target, _, err := out.resolved.Reply(core.ReplyValues{ProviderUnitID: thread.ProviderUnitID, ThreadParts: thread.ThreadParts})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(message)
	if err != nil {
		return "", stack.Wrap(err)
	}
	id, err := b.postTemplate(ctx, line, thread, target, body)
	if errors.Is(err, harness.ErrCorrectable) {
		return "", err
	}
	// Only Meta's refusal says the template was not sent. After any other failure Meta may have
	// sent it, even after an error of client.Do, which cannot tell whether Meta got the request.
	if err != nil {
		return "", fmt.Errorf("%w: %w", whatsapptemplate.ErrUnconfirmed, err)
	}
	b.sent(thread)
	b.logger.Info("sent a WhatsApp template", "app_id", thread.CustomerID, "connection", connection.ID, "channel", thread.ChannelID,
		"template", template.Name, "language", template.Language)
	return id, nil
}

// graph is how the bridge reaches Meta's Graph API for a connection: a metagraph client on the
// connection's own client, which puts its token on each request, and the connection and scheme
// that b.refused needs when Meta refuses that token.
type graph struct {
	meta   metagraph.Client
	ref    core.ConnectionRef
	scheme core.Scheme
}

// graphOf returns the graph of connection, using scheme to put its credential on each request.
func (b *Bridge) graphOf(connection store.ConnectorConnection, scheme core.Scheme) graph {
	ref := core.ConnectionRef{CustomerID: connection.CustomerID, ConnectionID: connection.ID}
	return graph{meta: metagraph.New(b.transports.Client(ref, scheme), sendTimeout), ref: ref, scheme: scheme}
}

// postTemplate posts the template's body to target and returns the id Meta gave the message.
func (b *Bridge) postTemplate(ctx context.Context, line graph, thread store.ChannelThread, target string, body []byte) (string, error) {
	answer, err := line.meta.Post(ctx, target, body)
	if err != nil {
		return "", err
	}
	if !answer.OK() {
		b.refused(ctx, line.ref, line.scheme, answer.Response, answer.Body)
		return "", b.metaRefusal(thread, "send", false, answer.Response, answer.Body)
	}
	// Meta answers a message it took with its id in messages[].id
	// (https://developers.facebook.com/docs/whatsapp/cloud-api/guides/send-messages).
	var sent struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(answer.Body, &sent); err != nil || len(sent.Messages) == 0 || sent.Messages[0].ID == "" {
		return "", stack.Wrap(fmt.Errorf("channelbridge: whatsapp answered a template with %d and no message id", answer.Response.StatusCode))
	}
	return sent.Messages[0].ID, nil
}

// customersThread returns the thread of channelID, and fails when that thread belongs to a
// customer other than customerID.
func (b *Bridge) customersThread(ctx context.Context, customerID, channelID string) (store.ChannelThread, error) {
	thread, err := b.store.ChannelThreads.Get(ctx, channelID)
	if err != nil {
		return store.ChannelThread{}, err
	}
	if thread.CustomerID != customerID {
		return store.ChannelThread{}, stack.Wrap(fmt.Errorf("channelbridge: %s is another customer's thread channel", channelID))
	}
	return thread, nil
}

// readTemplate reads the template called name in language from the WABA's templates, «GET
// /<WHATSAPP_BUSINESS_ACCOUNT_ID>/message_templates»
// (https://developers.facebook.com/docs/graph-api/reference/whats-app-business-account/message_templates/),
// page by page (metagraph's Pages). Meta's name filter matches part of a name: a probe of v25.0
// on December 3, 2026 asked for name=jaspers_market and got four templates. So the template asked
// for can be on a later page. described is whether the read is for the tool's description, whose
// refusals are logged at most once a minute (metaRefusal).
func (b *Bridge) readTemplate(ctx context.Context, line graph, thread store.ChannelThread, waba, name, language string,
	described bool) (whatsapptemplate.Template, error) {
	query := url.Values{"name": {name}, "language": {language}, "fields": {templateFields}}
	var missing *whatsapptemplate.Refusal
	for page, err := range line.meta.Pages(ctx, url.PathEscape(waba)+"/message_templates", query) {
		if errors.Is(err, metagraph.ErrMorePages) {
			return whatsapptemplate.Template{}, stack.Wrap(fmt.Errorf("channelbridge: template %q in %q is not in the first %d pages of the account's templates: %w",
				name, language, metagraph.MaxPages, err))
		}
		if err != nil {
			return whatsapptemplate.Template{}, err
		}
		if !page.OK() {
			b.refused(ctx, line.ref, line.scheme, page.Response, page.Body)
			return whatsapptemplate.Template{}, b.metaRefusal(thread, "read", described, page.Response, page.Body)
		}
		template, err := whatsapptemplate.Find(page.Body, name, language)
		if !errors.As(err, &missing) {
			return template, err
		}
	}
	return whatsapptemplate.Template{}, correctable(missing)
}

// metaRefusal is what the model is told of an answer in which Meta refused to read or send a
// template. The step picks the text: whatsapptemplate.ReadFailure for a refused read, and
// whatsapptemplate.SendFailure for a refused send. Meta's error code picks the text of a read,
// and its code and error_subcode pick the text of a send. The log gets only Meta's code,
// error_subcode and fbtrace_id: Meta's message and details can hold a person's text or a URL
// with a token. An answer with no code is the router's failure. A refusal of a read for the tool's
// description (described) is logged at most once a minute, since every session of the line reads
// again. A send, and the read it makes, is logged every time, so each keeps its fbtrace_id.
func (b *Bridge) metaRefusal(thread store.ChannelThread, step string, described bool, response *http.Response, answer []byte) error {
	refused, found := metagraph.ReadRefusal(answer)
	if !found {
		return stack.Wrap(fmt.Errorf("channelbridge: whatsapp answered a template %s with %d and no error code", step, response.StatusCode))
	}
	if !described || b.templateCache.warnDue("refusal", thread.CustomerID) {
		b.logger.Warn("WhatsApp refused a template", "step", step, "app_id", thread.CustomerID, "connection", thread.ConnectionID,
			"channel", thread.ChannelID, "status", response.StatusCode, "code", refused.Code,
			"error_subcode", refused.Subcode, "fbtrace_id", refused.TraceID)
	}
	failure := whatsapptemplate.ReadFailure(refused.Code)
	if step == "send" {
		failure = whatsapptemplate.SendFailure(refused.Code, refused.Subcode)
	}
	return harness.Correctable(errors.New(failure.Message))
}

// templateHeldBack is what the model is told when refusesReply keeps a template from the person.
// A store that failed is the router's failure.
func templateHeldBack(err error) error {
	switch {
	case errors.Is(err, ErrOptedOut):
		return harness.Correctable(errors.New("the person opted out of WhatsApp messages from this business: " +
			"do not send them anything on WhatsApp"))
	case errors.Is(err, ErrHeldBack), errors.Is(err, dlc.ErrUnpaid):
		return harness.Correctable(errors.New("this WhatsApp line cannot send to this person now: " +
			"do not send this template again in this conversation"))
	}
	return err
}

// correctable marks a whatsapptemplate refusal for the model to read. Any other error stays the
// router's.
func correctable(err error) error {
	var refusal *whatsapptemplate.Refusal
	if errors.As(err, &refusal) {
		return harness.Correctable(err)
	}
	return err
}
