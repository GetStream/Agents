package api

import (
	"reflect"
	"strings"
)

// deviceRefusal is what an end user's device is told when it sends field of a new session's
// request, which only a backend may send: the field named, and the reason its serverside tag
// gives.
func deviceRefusal(field string) APIError {
	for sent := range reflect.TypeFor[CreateSessionRequest]().Fields() {
		if name, _, _ := strings.Cut(sent.Tag.Get("json"), ","); name == field {
			reason, marked := sent.Tag.Lookup(serverSideTag)
			if !marked {
				panic(field + " is not marked " + serverSideTag)
			}
			return APIError{Type: ErrorTypePermission, Code: codeServerSideOnly, Message: field + " is sent server-side: " + reason}
		}
	}
	panic(field + " is not a field of CreateSessionRequest")
}
