package errcode

// Page is the docs page that explains each code in Entries, under an anchor of its own name.
const Page = "https://getstream.io/agents/docs/api/errors/"

// DocURL is the section of Page that explains code.
func DocURL(code string) string { return Page + "#" + code }

// Entry is one code that a user of the API can get, as Page explains it. The spec lists the
// entries as x-error-codes, and the docs page is made from that list.
type Entry struct {
	Code string
	// Status is the HTTP status of an error answer with Code. It is 0 for a code that only a
	// stored field carries.
	Status int
	// Description is markdown: what the code means, then what the caller can do.
	Description string
}

// Excluded are the codes that no user of the API gets, each with the reason. Every constant of
// this package is in Entries or in Excluded.
var Excluded = map[string]string{
	DefaultTier:     "only the management API of the usage service answers with it",
	CreditNotFound:  "only the management API of the usage service answers with it",
	NotReversible:   "only the management API of the usage service answers with it",
	AlreadyReversed: "only the management API of the usage service answers with it",

	Refused:     "a reason of a routed request, for diagnostics",
	KeyRefused:  "a reason of a routed request, for diagnostics",
	Panic:       "a reason of a routed request, for diagnostics",
	BuildFailed: "a reason of a routed request, for diagnostics",
	StartFailed: "a reason of a routed request, for diagnostics",

	InvalidPrice:         "only Stream staff call the price list operations",
	PriceMetersMismatch:  "only Stream staff call the price list operations",
	PriceTiersMismatch:   "only Stream staff call the price list operations",
	SKUInUse:             "only Stream staff call the price list operations",
	SKUChanged:           "only Stream staff call the price list operations",
	ConfirmationRequired: "only Stream staff call the price list operations",
	IdempotencyKeyReused: "only Stream staff call the price list operations, and the usage service",
	PriceChangeInForce:   "only Stream staff call the price list operations",
	PriceChangeExists:    "only Stream staff call the price list operations",
	PriceListNotSeeded:   "only Stream staff call the price list operations",
	PriceListBusy:        "only Stream staff call the price list operations",

	SandboxLimit: "only logs and metrics use it: the answer to a sandbox over a limit is tier_limit_reached",
}

// Entries are the codes that a user of the API can get.
var Entries = []Entry{
	{InvalidRequest, 400, "The request is not correct, for the reason that the message gives. " +
		"Correct the request, then send it again. " +
		"As the `error_code` of a knowledge page, the router cannot get the URL of the page."},
	{Unauthenticated, 401, "The request does not have the credentials that its route needs. " +
		"For example, a webhook delivery has no correct signature. The message tells what is missing."},
	{Forbidden, 403, "The caller is authenticated, but it cannot do this. The message tells why."},
	{PaymentRequired, 402, "The organization cannot pay for the work. The message tells why. " +
		"A more specific code, such as `insufficient_credits`, usually replaces this code."},
	{NotFound, 404, "The resource that the path names does not exist, or the caller cannot see it. " +
		"The message gives the resource and its ID. Make sure that the ID is correct."},
	{MethodNotAllowed, 405, "The route does not accept this HTTP method. Use a method that the route accepts."},
	{NotAcceptable, 406, "The route cannot send a response in a format that the `Accept` header of the request accepts. " +
		"Accept `application/json`."},
	{Conflict, 409, "The request conflicts with the current state of the resource. The message tells what to do first."},
	{Gone, 410, "The data that the request asks for is not available now. The message tells why."},
	{PayloadTooLarge, 413, "The request body is larger than the route accepts. Send a smaller body."},
	{UnsupportedMediaType, 415, "The route does not accept the content type or the encoding of the request body. " +
		"Send the body in a content type that the route accepts."},
	{RateLimited, 429, "The request is over a limit, for example the daily quota of an end user or a limit of a provider. " +
		"Wait, then send the request again. " +
		"If the response has a `Retry-After` header, wait that number of seconds."},
	{InternalError, 500, "The router failed, and the request is not the cause. The message is only \"something went wrong\". " +
		"To find the cause, give the `X-Request-Id` header of the response to Stream support."},
	{Unavailable, 503, "A service that the request needs is not available now. Send the request again later. " +
		"As the `error_code` of a knowledge document or page, the router could not read it and reads it again."},
	{Timeout, 504, "The work did not end before its time limit. For a run, start it again, or set a longer `timeout_ms`. " +
		"For an import, send the body without pauses. " +
		"As the error of a detection or an image generation, the provider did not end in time."},

	{ValidationFailed, 400, "One or more fields of the request are not correct. " +
		"`exception_fields` gives the path of each incorrect field and a text to show at it. " +
		"Correct those fields, then send the request again."},
	{MissingOrganization, 400, "The request does not name an organization. " +
		"Use an API key of an organization, or a token with an `organization_id` claim."},
	{ServerSideOnly, 403, "A client device sent an operation, or a field, that only a backend can send. " +
		"An example is the `instructions` of a scheduled task. " +
		"Call the operation from your backend with a server token, or remove the field from the request of the device."},
	{PermissionDenied, 403, "The token does not give a permission that the request needs. " +
		"The message names each permission that is missing. Use a token with those permissions."},
	{NotConfigured, 400, "This deployment does not have the feature that the request uses. " +
		"`context.feature` names the feature. A retry does not fix this."},
	{ContactDuplicate, 409, "Another contact of the campaign has the same `to_number`. Use a different number."},
	{CampaignLocked, 409, "The state of the campaign does not allow the change. " +
		"For example, after a launch only `name`, `from_number` and `concurrency` can change. The message tells what the state allows."},
	{CampaignNotReady, 400, "The campaign does not have all that it needs to call people. " +
		"The message tells what is missing. Add it, then launch the campaign again."},
	{ConsentRequired, 400, "The launch does not confirm that the people of the campaign agreed to get calls. " +
		"Set `consent` to `true`."},
	{KnowledgeBaseInUse, 409, "Agent configs use the knowledge base, so the router does not delete it. " +
		"The message names the agent configs. Change their `knowledge_namespace` first."},
	{ProviderTakesNoKey, 400, "This deployment does not use the key of a customer for the provider. " +
		"The message names the providers that accept a key."},
	{CardedSessionToNative, 400, "The session started with episode cards, so it cannot change to a speech-to-speech model. " +
		"Start a new session to use that model."},
	{UnsyncedChanges, 409, "The sync would replace changes that were made after the last sync. The message names them. " +
		"Get them with `GET /v1/agents/configs/{id}/changes`, then sync again with `base_change`."},
	{PhoneNumberNeedsAddress, 400, "The phone number needs a verified address, and the router cannot give one. " +
		"Select a different number."},
	{PhoneVendorFailed, 503, "The phone vendor did not complete the request. Try again later. " +
		"If the error continues, contact Stream support."},
	{CallNotConfirmed, 503, "The phone vendor did not confirm the call or the transfer, so the call can still ring. " +
		"Do not place the call again immediately."},
	{CallRefused, 403, "The router refused a call or a transfer to the number. " +
		"For example, the person opted out, or the number is a premium-rate number. " +
		"The message gives the reason. A retry to the same number does not fix this."},
	{SandboxMinutesReached, 403, "The sandboxed app used all its call minutes for the day. " +
		"The minutes are available again on the next day."},
	{PhoneNumberSettling, 409, "The phone vendor still sets up the new phone number. Release it again after one minute."},
	{TelephonySuspended, 403, "The telephony of the app is suspended. Contact Stream support."},
	{VerificationRequired, 403, "The organization is not verified. Verify it in the Stream dashboard."},
	{NameTaken, 409, "Another resource of the same kind already has this name. " +
		"For a skill, another skill of the same agent config has it. Use a different name."},
	{ImportRunning, 409, "An import of the app already runs on this router. " +
		"Wait until it ends, then start the import again."},
	{ShardUnavailable, 503, "No region where this agent can run is available now, or this deployment has none. " +
		"For a socket, the message names the region to open it in. Otherwise, try again later."},
	{InvalidTimezone, 400, "A timezone in the request is not a timezone that the router knows. " +
		"Use an IANA name, for example `Europe/Amsterdam`."},
	{TooManyTasks, 409, "The user has the maximum number of active scheduled tasks for this agent config. " +
		"Delete or pause a scheduled task first."},
	{TaskChanged, 409, "The scheduled task changed during the request, for example because of a pause, an edit or a delivery. " +
		"The router saved nothing. Get the task again, then send the request again."},
	{RoleTaken, 409, "Another live agent config of the app has this role. Only one agent config can have a role. " +
		"Remove the role from this agent config, or from the other one."},
	{ChannelConnectionTaken, 409, "Another live agent config binds the channel connection as fixed. " +
		"Only one agent answers the messages of a channel connection. The message names that agent config. " +
		"Remove the binding from it, or use a different connection."},
	{NoOAuthClient, 400, "The connector has no OAuth client, so the consent cannot start. " +
		"The message names each way to give the connector a client. Add a client, then start the consent again."},
	{ScopeSubsetOutdated, 409, "The scopes that the app asks its users for do not cover what the request needs. " +
		"Set them again with `PUT /v1/agents/connectors/{id}/scopes`."},
	{InvalidConfig, 400, "The agent config of the run cannot start a session, " +
		"or the run has images and the agent cannot read images. Correct the agent config, then start the run again."},
	{ConcurrencyLimited, 429, "The app has the maximum number of runs in progress. " +
		"Start the run again after the number of seconds in the `Retry-After` header."},
	{ModelFailed, 503, "The model failed, or it gave no answer. Start the run again."},
	{PromptInjection, 400, "The prompt injection screen of the policy refused the input, " +
		"for example a message or a tool result. A retry with the same input does not fix this."},
	{PromptInjectionUnchecked, 503, "The prompt injection screen could not check the input in time, " +
		"and the policy does not let unchecked input through. Send the request again later."},
	{ImageUnavailable, 400, "The router could not get an image of the run, or the image is not a JPEG, PNG, WebP or GIF image. " +
		"Make sure that the URL of the image is correct, or send a different image."},
	{InvalidImage, 400, "The data of an image is not a JPEG, PNG, WebP or GIF image, " +
		"also when the media type of the request says that it is. Send the image in one of those formats."},
	{DocumentTooLarge, 413, "A file has too many pages or too much text, alone or with the files of the conversation. " +
		"The message gives the limit. Send a smaller file."},
	{DocumentUnreadable, 400, "The router cannot read a file. For example, the file has a password, it is damaged, or it has no text. " +
		"Send a copy without a password, or a copy with a text layer."},
	{InvalidUsageCategories, 400, "The usage categories of the token are not correct. " +
		"The message tells which rule a category does not obey. Correct the `usage_categories` and `team` claims of the token."},
	{MemoryUnavailable, 503, "The memory store did not delete what the request names. The router deleted nothing. " +
		"Send the same request again later."},
	{PhoneTaken, 409, "The phone number is linked to another user of the app. Unlink it from that user first."},
	{BranchLimitReached, 409, "The conversation has 100 edit and regenerate points, the maximum. " +
		"Questions and reads continue to work. Continue the conversation in a new chat."},
	{BranchUnavailable, 410, "An operation, for example a memory truncate, deleted the copies of the hidden branch. " +
		"You cannot read the branch or bring it back."},
	{BranchTooLong, 409, "The branch has more than 100 messages to send again. Continue the conversation in a new chat."},
	{SwitchUnfinished, 409, "A regenerate, an edit or a branch switch of the conversation did not complete. " +
		"Send the request again: it completes the switch first."},
	{CallUnanswered, 409, "Nobody answered the call of the phone session. The message gives how the call ended. " +
		"The router does not open the session."},
	{MissingCustomer, 401, "The router cannot find which app sent the request: the credentials are missing or not correct. " +
		"Send the request with the credentials of your app."},
	{ToolNotConfigured, 400, "The request asks for a function that no tool group of the agent config names. " +
		"The message names the function. Add it to a tool group under `tools` in the agent config."},

	{AccountSuspended, 403, "The organization is suspended. The router refuses each request until Stream restores the organization. " +
		"Contact Stream support. As the error code of a scheduled task run, the router did not deliver the run for this reason."},
	{InsufficientCredits, 402, "The organization has no credit. The router refuses work that costs money until the organization adds credit. " +
		"As the error code of a scheduled task run, the router did not deliver the run for this reason."},
	{TopUpRequired, 402, "The organization has only trial credit, and the work needs paid credit. Add credit to the organization."},
	{SystemLimitReached, 402, "The organization reached its hard spend limit for the day or the month. " +
		"The message gives the time of the reset. " +
		"As the error code of a scheduled task run, the router did not deliver the run for this reason."},
	{SpendLimitReached, 402, "A spend limit of the organization is spent. The message gives the limit and the time of its reset. " +
		"The router refuses each retry before that time. " +
		"As the error code of a scheduled task run, the router did not deliver the run for this reason."},
	{UserLimitReached, 429, "A spend limit on the end user of the request is spent. This stops only that user. " +
		"Wait the number of seconds in the `Retry-After` header. " +
		"As the error code of a scheduled task run, the router did not deliver the run for this reason."},
	{TierLimitReached, 400, "The work is above a tier limit of the organization. `context.limit` names the limit. " +
		"As the error code of a scheduled task run, the tier limits do not allow the call or the text."},
	{SpendCheckUnavailable, 503, "The router cannot check the spend of the organization now, so it refuses work that costs money. " +
		"Wait the number of seconds in the `Retry-After` header. " +
		"As the error code of a scheduled task run, the router did not deliver the run for this reason."},
	{BudgetMoved, 400, "The policy has a `budget`. Spend limits replace budgets. Set spend limits with `/v1/spend/limits`."},
	{PhoneNumberHeldElsewhere, 409, "Another app has the phone number. Use a different number."},
	{WrongRegion, 403, "The `routing_policy` of the app does not allow the region of the request. " +
		"Send the request again to the URL in the `Stream-Region-URL` header."},
	{LimitAboveParent, 400, "The spend limit is above a limit of its parent in the same interval. " +
		"The message names the limit of the parent. Set a lower amount."},
	{LimitExists, 409, "The subject already has a limit at that level and interval. " +
		"The message gives the ID of that limit. Change that limit."},
	{NoLimit, 409, "The subject has no spend limit to reset or to grant past. Make a limit first."},
	{UseTeam, 400, "A category starts with `team:`. Use the `team` field for a team."},
	{InvalidExpiry, 400, "The `expires_at` of the grant is not in the future, or it is more than 366 days away."},
	{TooManyGrants, 409, "The organization has 20 live grants, the maximum. Revoke a grant first."},

	{ProviderFailed, 0, "As the error of a detection, an OCR read or an image generation: the provider failed. Try again."},
	{Cancelled, 0, "As the error of a detection, an OCR read or an image generation: the caller stopped the request."},
	{UnsupportedOption, 0, "As the error of a detection, an OCR read or an image generation: " +
		"no model can use the options of the request. Remove the option, or use a model that supports it."},
	{ContentFiltered, 0, "As the error of an image generation: a safety filter blocked the prompt or the image. " +
		"Change the prompt."},

	{ScheduleInPast, 400, "The time of the schedule is in the past, or the schedule has no occurrence left. " +
		"Give a time in the future."},
	{ScheduleTooFar, 400, "A one-time schedule, or an `in` duration, is more than one year in the future. Give an earlier time."},
	{TimezoneUnknown, 400, "The request gives no timezone, and the user and the agent config have no timezone. " +
		"Give a `timezone` in the schedule."},
	{InvalidRepeat, 400, "The router does not accept the `repeat` rule of the schedule. " +
		"The message names the part that it refused. Correct the rule."},
	{IntervalTooShort, 400, "The request moves a run to less than 15 minutes from now, and earlier than the run that it replaces. " +
		"Move it to 15 minutes from now or later."},
	{InvalidSchedule, 400, "The router cannot read the schedule. For example, it has both `at` and `in`, or neither, " +
		"a date, time or duration is not correct, or it has `until` without `repeat`. The message tells which. Correct the schedule."},

	{DeliveryFailed, 0, "As the error code of a scheduled task run: the router did not deliver the run. " +
		"The router logs the full error."},
	{TimedOut, 0, "As the error code of a scheduled task run: the delivery did not end in its time limit."},
	{ScheduleUnreadable, 0, "As the error code of a scheduled task run: the router cannot read the stored schedule, " +
		"so it paused the task. Give the task a new schedule."},
	{UserOnCall, 0, "As the error code of a scheduled task run: the user was on a call during the delivery."},
	{ChannelUnreachable, 0, "As the error code of a scheduled task run: the channel did not reach the user, " +
		"for example because the user opted out."},
	{NoReply, 0, "As the error code of a scheduled task run: the agent gave no reply to send."},
	{ReplyFailed, 0, "As the error code of a scheduled task run: the reply of the agent failed or did not complete."},
	{NoPhoneNumber, 0, "As the error code of a scheduled task run: the router has no phone number to call the user on."},
	{NoAgentNumber, 0, "As the error code of a scheduled task run: the agent has no phone number to call from."},
	{NotAnswered, 0, "As the error code of a scheduled task run: nobody answered the call. The router does not call again."},
	{AlreadyCalled, 0, "As the error code of a scheduled task run: an earlier attempt already called the user for this occurrence."},
	{OutsideWindow, 0, "As the error code of a scheduled task run: the person of the WhatsApp thread last wrote " +
		"more than 24 hours ago, and the router sent no template."},
	{ThreadGone, 0, "As the error code of a scheduled task run: the message thread of the task does not exist, " +
		"or it is not the thread of the user."},
	{ConnectionRemoved, 0, "As the error code of a scheduled task run: the line of the thread was removed."},
	{NotInTeam, 0, "As the error code of a scheduled task run: the user who made the task is not in the team of the agent config."},
	{TaskPaused, 0, "As the error code of a missed scheduled task run: the time of the run came while the task was paused."},
}
