package routing

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

func TestTagsValidateRejectsNUL(t *testing.T) {
	if err := (Tags{"env": "prod\x00drop"}).Validate(); err == nil {
		t.Fatal("expected Tags.Validate to reject NUL byte in tag value")
	}
	if err := (Tags{"env": "prod"}).Validate(); err != nil {
		t.Fatalf("expected clean tags to pass, got %v", err)
	}
}

func TestValidateRequestID(t *testing.T) {
	if err := ValidateRequestID("agent_id", ""); err != nil {
		t.Fatalf("expected empty id to pass, got %v", err)
	}
	if err := ValidateRequestID("agent_id", strings.Repeat("a", usage.MaxIDLength)); err != nil {
		t.Fatalf("expected max-length id to pass, got %v", err)
	}
	if err := ValidateRequestID("agent_id", strings.Repeat("a", usage.MaxIDLength+1)); err == nil {
		t.Fatal("expected overlong agent_id to fail")
	}
	if err := ValidateRequestID("call_id", "call\x001"); err == nil {
		t.Fatal("expected NUL byte in call_id to fail")
	}
}

func TestEventOfSanitizesBeforeShipping(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	row := store.Request{
		UsageID:        uuid.New(),
		Modality:       "llm",
		CustomerID:     "app-1",
		OrganizationID: "org-1",
		APIKey:         "key-1",
		UserID:         "auth0|bad-user\x00",
		AgentID:        strings.Repeat("a", 4000) + "\x00",
		CallID:         strings.Repeat("c", 4000) + "\x00",
		SessionID:      "sess\x00" + strings.Repeat("s", 500),
		Provider:       "openai",
		Model:          "gpt-4o",
		StartedAt:      now,
		InputTokens:    100,
		Billable:       true,
		Success:        true,
		Tags:           map[string]string{"env": "prod\x00" + strings.Repeat("x", 500)},
		Attributes:     map[string]string{"k\x00": "v\x00" + strings.Repeat("y", 2000)},
	}

	ev := eventOf(row, "router:test")
	if err := ev.Check(now); err != nil {
		t.Fatalf("expected sanitized event to pass usage.Event.Check, got %v", err)
	}
	if ev.UserID != "" {
		t.Fatalf("expected invalid user_id to be dropped on event, got %q", ev.UserID)
	}
	if len(ev.AgentID) > usage.MaxIDLength {
		t.Fatalf("expected agent_id <= %d bytes, got %d", usage.MaxIDLength, len(ev.AgentID))
	}
	if len(ev.CallID) > usage.MaxIDLength {
		t.Fatalf("expected call_id <= %d bytes, got %d", usage.MaxIDLength, len(ev.CallID))
	}
	if strings.ContainsRune(ev.Tags["env"], 0) {
		t.Fatal("expected NUL stripped from tag value")
	}
}
