package permission

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// The values of the check label of WouldRefuse. A session feature that enforce would refuse with a 403
// and one it would take out are counted apart, so that shadow shows which apps would get a 403.
const (
	CheckOperation     = "operation"
	CheckSessionRefuse = "session_refuse"
	CheckSessionDrop   = "session_drop"
)

// WouldRefuse counts what ROUTER_PERMISSIONS_MODE=shadow admitted and enforce would have refused.
// It is here so that each check, in whatever package it runs, counts in the one metric.
var WouldRefuse = promauto.NewCounterVec(prometheus.CounterOpts{
	Namespace: "router",
	Name:      "permissions_would_refuse_total",
	Help: "Requests of end-user devices that shadow mode admitted and enforce would have refused, by check " +
		"(operation for an operation the device may not call; session_refuse for a feature the device asked " +
		"for in a session it opened, which enforce refuses with a 403; session_drop for a feature of the " +
		"agent config, which enforce takes out of the session), " +
		"by auth (the kind of caller whose permissions applied; a guest the router minted is guest), " +
		"and by operation (the operation id, or for session_refuse and session_drop the permission of the " +
		"feature).",
}, []string{"check", "auth", "operation"})
