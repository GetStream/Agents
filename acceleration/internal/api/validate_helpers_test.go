package api

import (
	"reflect"
	"strings"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/serverside"
)

// deviceRefusal is what an end user's device is told when it sends field of a new session's
// request, which only a backend may send.
func deviceRefusal(field string) APIError {
	for sent := range reflect.TypeFor[CreateSessionRequest]().Fields() {
		if name, _, _ := strings.Cut(sent.Tag.Get("json"), ","); name == field {
			if !serverside.Marked(sent) {
				panic(field + " is not marked " + serverside.Tag)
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

// memoryUserRefusal is what an end user's device is told when it sends memory.user_id, which only a backend may send.
var memoryUserRefusal = APIError{
	Type:    ErrorTypePermission,
	Code:    codeServerSideOnly,
	Message: "field memory.user_id can only be sent using server-side authentication",
}
