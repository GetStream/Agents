package permission

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// WouldRefuse counts what ROUTER_PERMISSIONS_MODE=shadow admitted and enforce would have refused.
// It is here so that each check, in whatever package it runs, counts in the one metric.
var WouldRefuse = promauto.NewCounterVec(prometheus.CounterOpts{
	Namespace: "router",
	Name:      "permissions_would_refuse_total",
	Help: "Requests of end-user devices that shadow mode admitted and enforce would have refused, by check " +
		"(operation for an operation the device may not call, session for a feature of a session it opened), " +
		"by auth (the kind of caller whose permissions applied; a guest the router minted is guest), " +
		"and by operation (the operation id, or for session the permission of the feature enforce would " +
		"refuse or take out).",
}, []string{"check", "auth", "operation"})
