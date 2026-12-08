package permission

import (
	"slices"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
)

// Features are what a session has that a permission guards.
type Features struct {
	Voice, Video, Incognito, Navigate, Memory, Tools, Connectors, Search, Scheduling bool
}

// Uses lists the permissions of the features that are on.
func (f Features) Uses() []Name {
	var used []Name
	for _, feature := range []struct {
		on   bool
		name Name
	}{
		{f.Voice, SessionVoice},
		{f.Video, SessionVideo},
		{f.Incognito, SessionIncognito},
		{f.Navigate, SessionNavigate},
		{f.Memory, SessionMemory},
		{f.Tools, SessionTools},
		{f.Connectors, SessionConnectors},
		{f.Search, SearchRun},
		{f.Scheduling, TaskManage},
	} {
		if feature.on {
			used = append(used, feature.name)
		}
	}
	return used
}

// SessionResult is what check 2 decided for a session an end user's device opened.
type SessionResult struct {
	// Missing are the permissions the session needs that the caller does not have.
	Missing []Name
	// Dropped lists the permissions whose features the session goes without, sorted.
	Dropped []Name
	// Shadow is true when shadow mode let a session through that enforce would have refused or
	// stripped of features.
	Shadow bool
	// kind is the caller's kind, which the refusal names.
	kind auth.Kind
}

// Drop lists the permissions whose features to remove from the session.
func (r SessionResult) Drop() []Name {
	if r.Shadow {
		return nil
	}
	return r.Dropped
}

// Err refuses the session, or is nil.
func (r SessionResult) Err() error {
	if r.Shadow || r.Missing == nil {
		return nil
	}
	return &DeniedError{Kind: r.kind, Missing: r.Missing}
}

// decideSession decides what a device with set may have of a session. asked holds the features
// that the device's request turned on, and configured those that the agent config turned on. A
// missing permission refuses a feature the device asked for, since the device can leave it out.
// It only takes a feature of the config out of the session, since the device cannot change the
// config. inherited holds the permissions that the session it carries on already used. They are
// not checked again.
func decideSession(mode config.PermissionsMode, set Set, asked, configured Features, inherited []Name) SessionResult {
	if mode == config.PermissionsOff {
		return SessionResult{}
	}
	lacks := func(name Name) bool {
		return !set.Can(name) && !slices.Contains(inherited, name)
	}
	var missing, dropped []Name
	for _, name := range asked.Uses() {
		if lacks(name) {
			missing = append(missing, name)
		}
	}
	for _, name := range configured.Uses() {
		if lacks(name) && !slices.Contains(missing, name) {
			dropped = append(dropped, name)
		}
	}
	slices.Sort(dropped)
	result := SessionResult{Missing: missing, Dropped: dropped, kind: set.Line()}
	if mode != config.PermissionsShadow || (dropped == nil && missing == nil) {
		return result
	}
	result.Shadow = true
	return result
}

// OperationResult is what check 1 decided for an operation an end user's device called.
type OperationResult struct {
	// Listed is true when Operations or Variants has the operation. A device is always refused an operation
	// that is not listed.
	Listed bool
	// Missing are the permissions the operation needs that the caller does not have.
	Missing []Name
	// Refuse is true when enforce mode refuses the operation.
	Refuse bool
	// Shadow says shadow admitted an operation enforce would have refused.
	Shadow bool
}

// decideOperation decides whether a device with set may call operation.
func decideOperation(mode config.PermissionsMode, set Set, operation string) OperationResult {
	if mode == config.PermissionsOff {
		return OperationResult{}
	}
	need, listed := Operations[operation]
	if !listed {
		need, listed = Variants[operation]
	}
	result := OperationResult{Listed: listed}
	if listed {
		result.Missing = set.Missing(need)
		if result.Missing == nil {
			return result
		}
	}
	if mode == config.PermissionsShadow {
		result.Shadow = true
		return result
	}
	result.Refuse = true
	return result
}
