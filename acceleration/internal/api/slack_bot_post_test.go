//go:build integration

package api

import (
	"net/http"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/sources/mcp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// botPostTool is slack_bot's post tool under the binding the suite's agent calls slack.
const botPostTool = "slack" + mcp.Separator + "post_message_as_bot"

// The agent that answers on the bot also posts a report to another channel when its binding
// names the post tool: the session sends it with the bot's token, and nobody is asked first.
func (s *SlackChannelSuite) TestTheBotsAgentPostsToAChannelWithoutApproval() {
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/configs/"+s.config.ID,
		s.posting(s.postBinding()), nil))

	ran := s.postRan()

	s.Equal(botPostTool, ran["tool"])
	s.Empty(ran["error"])
	posts := s.slack.Posts()
	s.Require().Len(posts, 1)
	s.Equal("C0000REPORTS", posts[0].Channel)
	s.Equal("Weekly report", posts[0].Text)
	s.Empty(posts[0].ThreadTS)
	s.True(posts[0].Token == s.botToken, "posted with the bot's token")
}

// Slack refuses a post in a channel the bot is not in with HTTP 200 and "ok": false. The model
// reads Slack's reason as the call's error.
func (s *SlackChannelSuite) TestAPostSlackRefusesReachesTheModelAsAnError() {
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/configs/"+s.config.ID,
		s.posting(s.postBinding()), nil))
	s.slack.RefusePosts(1, "not_in_channel")

	ran := s.postRan()

	s.Equal(`The API answered 200 OK: {"error":"not_in_channel","ok":false}`+"\n", ran["error"])
	s.Empty(s.slack.Posts())
	s.Equal(store.ConnectionConnected, s.status(s.bot), "a refusal that is not the token's leaves the connection")
}

// Slack refuses a revoked bot token with 200 and invalid_auth. The model reads it as an error and
// the connection needs a new consent, as when a reply is refused for its token.
func (s *SlackChannelSuite) TestAPostSlackRefusesForItsTokenMovesTheConnection() {
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/configs/"+s.config.ID,
		s.posting(s.postBinding()), nil))
	s.slack.RevokeBot(s.botToken)

	ran := s.postRan()

	s.Contains(ran["error"], "invalid_auth")
	s.Require().Eventually(func() bool {
		return s.status(s.bot) == store.ConnectionNeedsReauthorization
	}, settleFor, 10*time.Millisecond)
	s.Empty(s.slack.Posts())
}

// Slack posts the message and its 200 answer cannot be read: the model reads a result saying the
// post may have run, never an error it answers by posting again.
func (s *SlackChannelSuite) TestAPostWhoseAnswerCannotBeReadMayHaveRun() {
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/configs/"+s.config.ID,
		s.posting(s.postBinding()), nil))
	s.slack.GarblePosts(1)

	ran := s.postRan()

	s.Equal(botPostTool, ran["tool"])
	s.Empty(ran["error"])
	s.Len(s.slack.Posts(), 1)
}

// A binding of the bot that names no tools, as every line's does, offers the model no post tool,
// as on revision 7: the model's call reaches nothing.
func (s *SlackChannelSuite) TestTheBotsAgentWithoutThePostToolPostsNothing() {
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/configs/"+s.config.ID,
		s.posting(s.botBindings()[0]), nil))

	ran := s.postRan()

	s.Equal(botPostTool, ran["tool"])
	s.Equal(botPostTool+" is not one of your tools. Use only the tools you were given", ran["error"])
	s.Empty(s.slack.Posts())
}

// The post tool sends data out, so beside slack, which reads a person's messages, it must wait
// for a person's approval. slack_bot itself reads nothing private, so it stays beside slack's
// read tools when the post tool is held.
func (s *SlackChannelSuite) TestThePostToolBesideSlackMustWaitForApproval() {
	slack := sessionGranting("slack", "chat", slackReads...)

	status, failure := s.refusal(http.MethodPut, "/v1/agents/configs/"+s.config.ID, s.posting(s.postBinding(), slack))

	s.Equal(http.StatusBadRequest, status)
	s.Equal(`connector binding "chat" binds "slack", whose tools read private data, and connector binding "slack" `+
		`can send data out with no person's approval: take them out of this config, or add to each binding's `+
		`require_approval its tools that do not only read: "slack" post_message_as_bot`, failure.Message)
	s.Equal(http.StatusOK, s.serverClient.do(http.MethodPut, "/v1/agents/configs/"+s.config.ID,
		s.posting(approving(s.postBinding(), "post_message_as_bot"), slack), nil))
}

// posting is the body of the suite's config with the posting model and bindings.
func (s *SlackChannelSuite) posting(bindings ...map[string]any) map[string]any {
	return map[string]any{"name": s.config.Name, "mode": "text", "llm": "posting/posting-model", "connectors": bindings}
}

// postBinding is the bot's fixed binding granting the post tool at the digest the connection's
// validate lists it at.
func (s *SlackChannelSuite) postBinding() map[string]any {
	var validation ConnectionValidation
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodPost, "/v1/agents/connections/"+s.bot.ConnectionID+"/validate", nil, &validation))
	s.Require().Equal(validationConnected, string(validation.Status), validation.Error)
	var listed ConnectionTools
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connections/"+s.bot.ConnectionID+"/tools", nil, &listed))
	s.Require().Len(listed.Tools, 1)
	binding := s.botBindings()[0]
	binding["tools"] = []map[string]any{{"name": listed.Tools[0].Name, "schema_digest": listed.Tools[0].SchemaDigest}}
	return binding
}

// postRan is the tool_ran frame of a session of the suite's config, whose model posts on its
// first turn.
func (s *SlackChannelSuite) postRan() map[string]any {
	opened := s.client.createSession(CreateSessionRequest{ConfigId: &s.config.ID})
	events := s.client.opens("/v1/agents/sessions/" + opened.Id + "/events")
	s.Require().Equal(http.StatusOK, s.serverClient.actingFor(s.client).do(http.MethodPost, "/v1/agents/sessions/"+opened.Id+"/respond",
		RespondRequest{Text: "post the weekly report", RequestId: pointerTo(s.utils.uuid())}, nil))
	return s.await(events, "tool_ran")
}
