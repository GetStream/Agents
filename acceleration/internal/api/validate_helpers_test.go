package api

import (
	"reflect"
	"strings"
)

// deviceRefusal is what an end user's device is told when it sends field of a new session's
// request, which only a backend may send.
func deviceRefusal(field string) APIError {
	for sent := range reflect.TypeFor[CreateSessionRequest]().Fields() {
		if name, _, _ := strings.Cut(sent.Tag.Get("json"), ","); name == field {
			if !isServerSideField(sent) {
				panic(field + " is not marked " + serverSideTag)
			}
			return APIError{
				Type:    ErrorTypePermission,
				Code:    codeServerSideOnly,
				Message: "field " + field + " can only be sent using server-side authentication",
			}
		}
	}
	panic(field + " is not a field of CreateSessionRequest")
}
