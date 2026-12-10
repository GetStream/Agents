package agentconfig

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// ParseGreeting returns the text and mode a greeting is stored as. Left out, there is none.
func ParseGreeting(greeting *schema.Greeting) (string, string) {
	if greeting == nil {
		return "", store.GreetingExact
	}
	if greeting.Mode == nil || *greeting.Mode == "" {
		return greeting.Text, store.GreetingExact
	}
	return greeting.Text, string(*greeting.Mode)
}

// ResumeHistoryOr writes the fields a caller sent over stored: a field left out keeps
// what is stored.
func ResumeHistoryOr(stored store.ResumeHistory, sent *schema.ResumeHistory) store.ResumeHistory {
	if sent == nil {
		return stored
	}
	if sent.IncludeTools != nil {
		stored.IncludeTools = sent.IncludeTools
	}
	stored.MaxMessages = schema.Override(stored.MaxMessages, sent.MaxMessages)
	stored.MaxCharacters = schema.Override(stored.MaxCharacters, sent.MaxCharacters)
	return stored
}
