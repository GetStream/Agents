//go:build integration

package api

import "net/http"

// salesforceReads are the tools salesforce.yaml lists in read_only_tools: the six tools of
// Salesforce's SObject Reads server.
var salesforceReads = []string{"find", "getObjectSchema", "getRelatedRecords", "getUserInfo",
	"listRecentSobjectRecords", "soqlQuery"}

// salesforceSendsOut is the 400 message for salesforce binding "crm" when it grants a tool in
// `unheld` that may send data out with no approval.
func salesforceSendsOut(unheld string) string {
	return `connector binding "crm" binds "salesforce", whose tools read private data, and connector binding "crm" ` +
		`can send data out with no person's approval: take them out of this config, or add to each binding's ` +
		`require_approval its tools that do not only read: "crm" ` + unheld
}

// A config that binds salesforce for its read tools alone is saved, whether it grants them by
// name or as tool_patterns with no wildcard.
func (s *ConfigsSuite) TestSalesforceWithOnlyItsReadToolsIsAccepted() {
	byName := s.createConfig(map[string]any{"name": "by-name",
		"connectors": []map[string]any{sessionGranting("salesforce", "crm", salesforceReads...)}})
	patterns := sessionGranting("salesforce", "crm")
	patterns["tool_patterns"] = salesforceReads
	byPattern := s.createConfig(map[string]any{"name": "by-pattern", "connectors": []map[string]any{patterns}})

	s.Len(value(byName.Connectors), 1)
	s.Equal(salesforceReads, *value(byPattern.Connectors)[0].ToolPatterns)
}

// Salesforce's tools read an org's CRM records, so a binding that grants a tool that updates a
// record needs it in require_approval. The message names that tool and not the read beside it.
func (s *ConfigsSuite) TestSalesforceGrantingAWriteToolWithoutApprovalIsRefusedAndHeldIsAccepted() {
	crm := sessionGranting("salesforce", "crm", "soqlQuery", "updateSobjectRecord")

	status, failure := s.serverClient.failure(http.MethodPost, "/v1/agents/configs",
		map[string]any{"name": "assistant", "connectors": []map[string]any{crm}})

	s.Equal(http.StatusBadRequest, status)
	s.Equal(salesforceSendsOut("updateSobjectRecord"), failure)
	created := s.createConfig(map[string]any{"name": "assistant",
		"connectors": []map[string]any{approving(crm, "updateSobjectRecord")}})
	s.Equal([]string{"updateSobjectRecord"}, value(created.Connectors)[0].RequireApproval)
}

// A wildcard can match a tool that writes, so it is refused until a require_approval entry holds it.
func (s *ConfigsSuite) TestSalesforceGrantedByAWildcardIsRefusedUntilApprovalHoldsIt() {
	every := sessionGranting("salesforce", "crm")
	every["tool_patterns"] = []string{"*"}

	status, failure := s.serverClient.failure(http.MethodPost, "/v1/agents/configs",
		map[string]any{"name": "assistant", "connectors": []map[string]any{every}})

	s.Equal(http.StatusBadRequest, status)
	s.Equal(salesforceSendsOut("*"), failure)
	created := s.createConfig(map[string]any{"name": "assistant", "connectors": []map[string]any{approving(every, "*")}})
	s.Len(value(created.Connectors), 1)
}
