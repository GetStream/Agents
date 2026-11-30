package api

import "github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"

// interceptors run in order before the handler of every operation, the ones register
// declares and the controllers humabind registers.
var interceptors = []humabind.InterceptorFor{
	serverSideInterceptor,
}
