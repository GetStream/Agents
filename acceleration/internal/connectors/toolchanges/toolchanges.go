// Package toolchanges counts the tools of built-in connectors that a provider changed, and
// raises the alert that asks Stream to review each change.
package toolchanges

import (
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/GetStream/Vision-Agents/acceleration/internal/alerts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
)

// labels name the item the alert is about. The digest is not one, since Slack's digests differ
// for each signed-in user and would add a series per user.
var labels = []string{"connector", "tool"}

var changed = promauto.NewCounterVec(prometheus.CounterOpts{
	Namespace: "router",
	Name:      "connector_tool_changed_total",
	Help: "Tools of a built-in connector that its provider lists with another schema digest than a connection " +
		"pinned or a config granted, counted each time a session or a validate finds one",
}, labels)

// Count counts each of tools, which the provider of connectorID lists with another schema digest
// than a connection expects. A custom connector is not counted, since its tool names come from
// the app's own server and have no bound.
func Count(connectorID string, tools []string) {
	if strings.HasPrefix(connectorID, core.CustomPrefix) {
		return
	}
	for _, tool := range tools {
		changed.WithLabelValues(connectorID, tool).Inc()
	}
}

// Alert is the condition of a changed built-in tool: one alert per connector and tool, at most
// once per limit. It is a warning, since the tool is only left out until someone approves it
// or saves the config at its new schema.
func Alert(limit time.Duration) alerts.Condition {
	return alerts.Condition{Name: "connector_tool_changed", Level: alerts.Warn,
		Items: alerts.IncreasedPer(changed, limit, labels, nil),
		Describe: func(string) string {
			return "the provider changed this built-in tool's description or input schema, so sessions stop " +
				"offering it on connections that pinned or granted the old one; review the change"
		}}
}
