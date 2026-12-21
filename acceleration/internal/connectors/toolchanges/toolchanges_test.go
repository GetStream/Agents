package toolchanges

import (
	"context"
	"crypto/rand"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/alerts"
)

// ToolChangesSuite counts changed tools as sessions and validate do, and reads what the alert
// holds and sends. The counter is the process's, so each test counts under a connector of its own.
type ToolChangesSuite struct {
	suite.Suite
	connector string
}

func TestToolChangesSuite(t *testing.T) {
	suite.Run(t, new(ToolChangesSuite))
}

func (s *ToolChangesSuite) SetupTest() {
	s.connector = "changed_" + strings.ToLower(rand.Text())
}

func (s *ToolChangesSuite) TestAChangedBuiltInToolIsSentAsOneWarningThatNamesItsConnectorAndTool() {
	Count(s.connector, []string{"search"})
	Count(s.connector, []string{"search"})

	events := s.sent()

	s.Require().Len(events, 1)
	event := events[0]
	item := s.connector + "/search"
	s.Equal(sentry.LevelError, event.Level, "a warn alert is sent at the error level")
	s.Equal("usage alert: connector_tool_changed "+item+": the provider changed this built-in tool's description "+
		"or input schema, so sessions stop offering it on connections that pinned or granted the old one; review the change",
		event.Message)
	s.Equal(map[string]string{"usage_alert": "connector_tool_changed", "item": item, "source": "router/test"}, event.Tags)
	s.Equal([]string{"usage_connector_tool_changed:test:" + item}, event.Fingerprint)
	s.Equal(sentry.Context{"value": 2.0, "increase": 2.0}, event.Contexts["usage_alert"])
}

func (s *ToolChangesSuite) TestEachToolOfAConnectorIsItsOwnAlert() {
	Count(s.connector, []string{"search", "create_page"})

	s.Equal(map[string]map[string]any{
		s.connector + "/search":      {"value": 1.0, "increase": 1.0},
		s.connector + "/create_page": {"value": 1.0, "increase": 1.0},
	}, s.held(Alert(time.Hour), time.Now()))
}

func (s *ToolChangesSuite) TestACustomConnectorsToolIsNotCounted() {
	custom := "custom_" + s.connector
	Count(custom, []string{"search"})

	s.Empty(s.heldOf(custom, Alert(time.Hour), time.Now()))
}

func (s *ToolChangesSuite) TestAToolIsAlertedAtMostOnceAnHour() {
	alert := Alert(time.Hour)
	start := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	Count(s.connector, []string{"search"})
	first := s.held(alert, start)
	Count(s.connector, []string{"search"})

	within := s.held(alert, start.Add(59*time.Minute))
	after := s.held(alert, start.Add(time.Hour))

	s.Equal(map[string]map[string]any{s.connector + "/search": {"value": 1.0, "increase": 1.0}}, first)
	s.Empty(within)
	s.Equal(map[string]map[string]any{s.connector + "/search": {"value": 2.0, "increase": 1.0}}, after)
}

// held is what alert holds at now for this test's connector.
func (s *ToolChangesSuite) held(alert alerts.Condition, now time.Time) map[string]map[string]any {
	return s.heldOf(s.connector, alert, now)
}

// heldOf is what alert holds at now for connector's tools.
func (s *ToolChangesSuite) heldOf(connector string, alert alerts.Condition, now time.Time) map[string]map[string]any {
	held := map[string]map[string]any{}
	for item, numbers := range alert.Items(now) {
		if strings.HasPrefix(item, connector+"/") {
			held[item] = numbers
		}
	}
	return held
}

// sent runs the alert once in a loop of its own, as the router's metering loop does, and returns
// the Sentry events it sent about this test's connector.
func (s *ToolChangesSuite) sent() []*sentry.Event {
	var mu sync.Mutex
	var events []*sentry.Event
	client, err := sentry.NewClient(sentry.ClientOptions{
		Environment: "test", BeforeSend: func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			mu.Lock()
			defer mu.Unlock()
			if strings.HasPrefix(event.Tags["item"], s.connector+"/") {
				events = append(events, event)
			}
			return nil
		},
	})
	s.Require().NoError(err)
	loop := alerts.New(alerts.Options{Hub: sentry.NewHub(client, sentry.NewScope()), Logger: slog.New(slog.DiscardHandler),
		Source: "router/test", Every: time.Hour, Limit: time.Hour}, Alert(time.Hour))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	loop.Run(ctx)
	mu.Lock()
	defer mu.Unlock()
	return events
}
