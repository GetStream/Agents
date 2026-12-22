// Package toolchanges counts the tools of built-in connectors that a provider changed, and
// raises the alert that asks Stream to review each change.
package toolchanges

import (
	"maps"
	"regexp"
	"slices"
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

// toolName is MCP's rule for a tool name (2025-11-25, «Tool Names»): 1 to 128 letters, digits,
// "_", "-" and ".". A name outside it is not counted, since it could be a label of any length.
var toolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

// Count counts each of tools as changed for the built-in connector of manifest: its provider
// lists them with another schema digest than a connection expects. It counts nothing when the
// app picks the server, since that server names the tools and the labels would have no bound.
// The app picks it for a custom connector, and for a built-in whose tool source endpoint takes
// a value from the connection.
func Count(manifest core.Manifest, tools []string) {
	if strings.HasPrefix(manifest.ID, core.CustomPrefix) || !fixedEndpoints(manifest) {
		return
	}
	for _, tool := range tools {
		if toolName.MatchString(tool) {
			changed.WithLabelValues(manifest.ID, tool).Inc()
		}
	}
}

// fixedEndpoints reports whether manifest writes each tool source's endpoint out in full, for
// every scheme. A placeholder takes a value from the connection, such as an input's host.
func fixedEndpoints(manifest core.Manifest) bool {
	sets := append([]map[string]string{manifest.Endpoints}, slices.Collect(maps.Values(manifest.SchemeEndpoints))...)
	for _, source := range manifest.ToolSources {
		for _, endpoints := range sets {
			if strings.Contains(endpoints[source.Endpoint], "{") {
				return false
			}
		}
	}
	return true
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
