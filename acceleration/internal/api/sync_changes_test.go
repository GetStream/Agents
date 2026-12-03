//go:build integration

package api

func (s *SyncSuite) TestAFirstSyncListsWhatItsDirectorySetAsAdded() {
	result := s.sync(map[string]any{
		"name": "deli", "hash": "v1", "mode": "text", "instructions": "Take orders.",
		"guardrail": "---\nenabled: false\n---\nOnly food.",
		"skills":    []map[string]string{deliSkill("refund", "Read the policy.")},
		"knowledge": []map[string]string{{"source": "menu.md", "text": "# Menu\n\nA club sandwich."}},
		"simulations": []map[string]any{
			{"name": "change of order", "scenario": "Swap the club for a wrap.", "assertion": "One wrap."},
		},
	})

	s.Equal([]SyncChange{
		{Kind: changedKnowledge, Name: "menu.md", Action: syncAdded},
		{Kind: changedSetting, Name: "guardrail", Action: syncAdded},
		{Kind: changedSetting, Name: "instructions", Action: syncAdded},
		{Kind: changedSetting, Name: "mode", Action: syncAdded},
		{Kind: changedSimulation, Name: "change of order", Action: syncAdded},
		{Kind: changedSkill, Name: "refund", Action: syncAdded},
	}, result.Changes, "the defaults a new agent gets are not listed")
}

func (s *SyncSuite) TestASyncListsOnlyWhatMovedSinceTheLastOne() {
	s.sync(map[string]any{
		"name": "deli", "hash": "v1", "instructions": "Take orders.",
		"skills": []map[string]string{deliSkill("refund", "Read the policy."), deliSkill("loyalty", "Count the stamps.")},
		"knowledge": []map[string]string{
			{"source": "menu.md", "text": "# Menu\n\nA club sandwich."},
			{"source": "hours.md", "text": "# Hours\n\nNine to five."},
		},
		"simulations": []map[string]any{
			{"name": "change of order", "scenario": "Swap the club for a wrap.", "assertion": "One wrap."},
			{"name": "off the menu", "scenario": "Ask for a milkshake.", "assertion": "No milkshake."},
		},
	})

	result := s.sync(map[string]any{
		"name": "deli", "hash": "v2", "instructions": "Take orders.",
		"guardrail": "---\nenabled: false\n---\nOnly food.",
		"skills": []map[string]string{deliSkill("refund", "Read the new policy."), deliSkill("loyalty", "Count the stamps.")},
		"knowledge": []map[string]string{
			{"source": "menu.md", "text": "# Menu\n\nA club sandwich."},
			{"source": "hours.md", "text": "# Hours\n\nNine to six."},
			{"source": "allergens.md", "text": "# Allergens\n\nNuts in the pesto."},
		},
		"simulations": []map[string]any{
			{"name": "change of order", "scenario": "Swap the club for a wrap.", "assertion": "One wrap, no fries."},
			{"name": "off the menu", "scenario": "Ask for a milkshake.", "assertion": "No milkshake."},
		},
	})

	s.False(result.Unchanged)
	s.Equal([]SyncChange{
		{Kind: changedKnowledge, Name: "allergens.md", Action: syncAdded},
		{Kind: changedKnowledge, Name: "hours.md", Action: syncChanged},
		{Kind: changedSetting, Name: "guardrail", Action: syncAdded},
		{Kind: changedSimulation, Name: "change of order", Action: syncChanged},
		{Kind: changedSkill, Name: "refund", Action: syncChanged},
	}, result.Changes, "the instructions, menu.md, loyalty and off the menu are as they were")
}

func (s *SyncSuite) TestASyncListsWhatItsDirectoryNoLongerHolds() {
	s.sync(map[string]any{
		"name": "deli", "hash": "v1", "instructions": "Take orders.",
		"guardrail": "---\nenabled: false\n---\nOnly food.",
		"skills":    []map[string]string{deliSkill("refund", "Read the policy."), deliSkill("loyalty", "Count the stamps.")},
		"knowledge": []map[string]string{
			{"source": "menu.md", "text": "# Menu\n\nA club sandwich."},
			{"source": "hours.md", "text": "# Hours\n\nNine to five."},
		},
		"simulations": []map[string]any{
			{"name": "change of order", "scenario": "Swap the club for a wrap.", "assertion": "One wrap."},
			{"name": "off the menu", "scenario": "Ask for a milkshake.", "assertion": "No milkshake."},
		},
	})

	result := s.sync(map[string]any{
		"name": "deli", "hash": "v2", "instructions": "Take orders.",
		"skills":    []map[string]string{deliSkill("refund", "Read the policy.")},
		"knowledge": []map[string]string{{"source": "menu.md", "text": "# Menu\n\nA club sandwich."}},
		"simulations": []map[string]any{
			{"name": "change of order", "scenario": "Swap the club for a wrap.", "assertion": "One wrap."},
		},
	})

	s.Equal([]SyncChange{
		{Kind: changedKnowledge, Name: "hours.md", Action: syncRemoved},
		{Kind: changedSetting, Name: "guardrail", Action: syncRemoved},
		{Kind: changedSimulation, Name: "off the menu", Action: syncRemoved},
		{Kind: changedSkill, Name: "loyalty", Action: syncRemoved},
	}, result.Changes)
}

func (s *SyncSuite) TestASkillPutBackAfterItWasTakenOutIsListedAsAdded() {
	both := []map[string]string{deliSkill("refund", "Read the policy."), deliSkill("loyalty", "Count the stamps.")}
	s.sync(map[string]any{"name": "deli", "hash": "v1", "skills": both})
	s.sync(map[string]any{"name": "deli", "hash": "v2", "skills": both[:1]})

	result := s.sync(map[string]any{"name": "deli", "hash": "v3", "skills": both})

	s.Equal([]SyncChange{{Kind: changedSkill, Name: "loyalty", Action: syncAdded}}, result.Changes,
		"the agent did not have it, whatever is still stored of it")
}

func (s *SyncSuite) TestASyncListsThePagesItSubscribedToChangedAndDropped() {
	pricing, refunds, hours := "https://example.com/pricing", "https://example.com/refunds", "https://example.com/hours"
	s.sync(map[string]any{"name": "librarian", "hash": "v1", "knowledge_urls": []map[string]any{
		{"url": pricing, "title": "Pricing"}, {"url": refunds}, {"url": hours, "refresh_hours": 24},
	}})

	result := s.sync(map[string]any{"name": "librarian", "hash": "v2", "knowledge_urls": []map[string]any{
		{"url": pricing, "title": "What a call costs"}, {"url": hours, "refresh_hours": 24},
		{"url": "https://example.com/faq"},
	}})

	s.Equal([]SyncChange{
		{Kind: changedKnowledgeURL, Name: "https://example.com/faq", Action: syncAdded},
		{Kind: changedKnowledgeURL, Name: pricing, Action: syncChanged},
		{Kind: changedKnowledgeURL, Name: refunds, Action: syncRemoved},
	}, result.Changes, "a page declared as it was is not listed, though it is read again")
}

func (s *SyncSuite) TestASyncThatMovesNothingSendsAnEmptyListOfChanges() {
	declaration := map[string]any{"name": "deli", "hash": "v1", "instructions": "Take orders."}
	s.sync(declaration)

	unchanged := s.sync(declaration)
	s.True(unchanged.Unchanged)
	s.NotNil(unchanged.Changes, "an empty list rather than none, which is what a router older than changes sends")
	s.Empty(unchanged.Changes)

	declaration["hash"] = "v2"
	rewritten := s.sync(declaration)
	s.False(rewritten.Unchanged)
	s.NotNil(rewritten.Changes)
	s.Empty(rewritten.Changes, "a new hash over the same directory moves nothing")
}

func deliSkill(name, instructions string) map[string]string {
	return map[string]string{"config_id": "", "name": name, "description": "a skill of the deli", "instructions": instructions}
}
