package store

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestRequestSanitizeStripsNULAndBoundsFields(t *testing.T) {
	origTags := map[string]string{"k": "val\x00" + strings.Repeat("t", 400)}
	origAttrs := make(map[string]string, 80)
	for i := range 80 {
		origAttrs[fmt.Sprintf("k%02d", i)] = "v\x00" + strings.Repeat("a", 1500)
	}

	req := Request{
		UsageID:        uuid.New(),
		CustomerID:     "app\x001",
		Modality:       "llm",
		OrganizationID: "org\x001",
		AgentID:        strings.Repeat("x", 3000) + "\x00",
		CallID:         strings.Repeat("y", 3000) + "\x00",
		SessionID:      strings.Repeat("z", 500) + "\x00",
		ErrorMessage:   "boom\x00msg",
		Tags:           origTags,
		Attributes:     origAttrs,
	}

	if err := prepareRequest(&req); err != nil {
		t.Fatalf("expected prepareRequest to succeed after sanitization, got %v", err)
	}
	if strings.ContainsRune(req.CustomerID, 0) || strings.ContainsRune(req.OrganizationID, 0) || strings.ContainsRune(req.ErrorMessage, 0) {
		t.Fatal("expected NUL bytes stripped from string fields")
	}
	if len(req.AgentID) != maxRequestIDBytes || strings.ContainsRune(req.AgentID, 0) {
		t.Fatalf("expected agent_id truncated to %d without NUL, got len=%d", maxRequestIDBytes, len(req.AgentID))
	}
	if len(req.CallID) != maxRequestIDBytes || len(req.SessionID) != maxRequestIDBytes {
		t.Fatalf("expected call_id and session_id truncated to %d", maxRequestIDBytes)
	}
	if len(req.Tags["k"]) != maxRequestTagValueBytes || strings.ContainsRune(req.Tags["k"], 0) {
		t.Fatalf("expected tag value truncated to %d without NUL, got len=%d", maxRequestTagValueBytes, len(req.Tags["k"]))
	}
	if !strings.ContainsRune(origTags["k"], 0) {
		t.Fatal("expected Sanitize not to mutate caller's Tags map in place")
	}
	if len(req.Attributes) != 64 {
		t.Fatalf("expected attributes capped at 64 entries, got %d", len(req.Attributes))
	}
	for k, v := range req.Attributes {
		if len(v) > maxRequestAttrValueBytes || strings.ContainsRune(v, 0) || strings.ContainsRune(k, 0) {
			t.Fatalf("expected sanitized attribute %q, got len=%d", k, len(v))
		}
	}
}
