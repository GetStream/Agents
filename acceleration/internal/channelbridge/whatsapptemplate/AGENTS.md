# internal/channelbridge/whatsapptemplate

Fills an approved WhatsApp message template with the agent's variables and builds the body that
sends it through Meta's Cloud API. It makes no request and reads no store: the caller reads the
template from Meta and sends the body. Its caller is the channel bridge's `SendTemplate`
(`../template.go`), which the `send_whatsapp_template` tool calls.

## Flow

```
caller: GET /{waba_id}/message_templates (Meta's answer, {"data": [...]})
  Find(answer, name, language)       the template with that exact name and language
                                     none: Refusal; an answer it cannot read: error
  Template.Fill(variables, to)
    status APPROVED                  else Refusal naming the status
    category UTILITY                 marketing, authentication or any other: Refusal, use a utility template
    components                       a media or location header, a footer or URL button
                                     with a variable, a flow, a carousel, another button
                                     or component type: Refusal naming it
    variables                        missing, empty or extra: one Refusal naming each
    length                           a header value over 60 characters, or a body over
                                     1024 with its values (32768 when the body is the
                                     only component): Refusal naming the value
  -> Message                         marshal it as the body of POST /{phone_number_id}/messages
caller: Meta answers {"error": {"code": ...}}
  SendFailure(code, subcode)         a refused send: Failure, Message for the model
  ReadFailure(code)                  a refused read: Failure, never a value to check
caller: no answer says what Meta did  ErrUnconfirmed: no other template in its place
```

## Variables

| Template text | Key the agent gives | Sent to Meta |
| --- | --- | --- |
| body `Hi {{1}}` | `1` | body parameter, by its number |
| body `Hi {{first_name}}` | `first_name` | body parameter with `parameter_name` |
| text header `Our {{1}} is on!` | `header.1` | header parameter, by its number |
| text header `Hello {{first_name}}` | `header.first_name` | header parameter with `parameter_name` |

The values of positional variables go in the order of their numbers: `Order {{2}} for {{1}}` with
`1` "Kanat" and `2` "1234" is sent as ["Kanat", "1234"]. Meta's overview says the variables «must be
ordered array index numbers, starting from 1», and also that real values «must appear in the order
in which their corresponding placeholders appear in the component text string». Its review rejects
a template whose variables are not sequential, so in an approved template both orders are the same.
Which one Meta follows for a text that writes `{{2}}` first has not been tried live. A variable that
appears twice is sent once. Named values carry their name and keep the order of the text.

A text header and the body both number their positional parameters from `{{1}}`, so the header's
key carries `header.`. A named parameter has only lowercase letters and underscores, so the dot
cannot clash with a body name.

## Rules

- **A `Refusal` is the model's to correct.** Its message says what is wrong with the call and
  what to do, in the words of "Messages for a caller" in `.claude/skills/go/errors.md`. The caller
  hands it to the model as `harness.Correctable`. Any other error (an answer from Meta that is not
  JSON) is the router's, and the model is told only that the tool failed.
- **Only utility templates are sent.** Meta reports a refused marketing message only in a status webhook, which the router does not read. The tool would answer "sent" for a message nobody got, and a recurring task would keep messaging a person who opted out (131050). The same holds for a per-user limit (131049) and a US number. So the router refuses any category but `UTILITY` before it calls Meta, after the status check and before the checks of the template's parts. The message tells the model to use a utility template. A template with no category is refused too.
- **Nothing is sent that Meta would refuse for a value we could have checked.** A missing
  variable would otherwise come back from Meta as 132000 after the send. Meta's Parameter object
  allows 60 characters in a header value. A body value counts against the body, which may have
  1024 characters with its values when the template has other components, and 32768 when the body
  is its only component. The refusal names the value for the model to shorten: the header value,
  or the longest value of the body. A text with no variable is what Meta approved, and it is never
  refused for its length.
- **Only text is filled.** A template whose send body needs a media id, a URL part, a flow token
  or a card is refused, and so is any button or component type this package does not know, so a
  type Meta adds later is never sent without its value.
- **A `Failure` never repeats Meta's text.** Each code Meta documents has a fixed message that says what to do next.
  - Do not send another template: a code that restricts the account, the phone number or the template (368, 131031, 131042, 131048, 132007), a code this package does not map, a missing permission (3, 10, 131005 and 200-299) and an expired token (190). A missing permission means the line's token lacks a permission: reading templates needs `whatsapp_business_management`.
  - Check each value: a value Meta refuses on a send (100, 131008, 131009, 132012, 132018). Code 100 with `error_subcode` 33 is an id the line's token cannot load, so it is told as a code this package does not map.
  - Shorten the values: a text that is too long on a send (132005).
  - A read of the templates sends no value, so `ReadFailure` tells the model not to send another template for the codes of the last two items.
  - The caller logs only Meta's `code`, `error_subcode` and `fbtrace_id`, never its `message` or `details`.
- **The model reads a template's text.** `Template.Text` is its text header and body with their
  variables, for the tool's description. Each is cut to Meta's limit (60 and 1024 characters),
  since the text comes from an answer we do not control.
- **No value and no number in a log line.** The package logs nothing; the variables and `to` are
  a person's.

## Sources

Every Meta field and code is cited in a comment next to it. The pages are under
https://developers.facebook.com/documentation/business-messaging/whatsapp/: `templates/overview`
(statuses, parameter formats, send body), `templates/components` (headers, footers, buttons),
`templates/utility-templates/utility-templates` (a send body for a template with buttons),
`templates/marketing-templates` and `templates/marketing-templates/per-user-limits` (what happens to a
marketing send), `marketing-messages/overview` (Cloud API stops marketing messages on October 13, 2027)
and `support/error-codes` (send errors).

`testdata/test_waba.json` is the test account's real answer to
`GET /{waba_id}/message_templates?fields=name,language,status,category,components,parameter_format`,
with every id and the paging cursors removed. `testdata/made_up.json` holds templates that
account does not have, built as Meta's pages show them.

## Tests

From `acceleration/`: `go test ./internal/channelbridge/whatsapptemplate`.
