package api

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/refusal"
)

// The answers live in refusal, so a controller can use them too. These delegates spare the call sites here.

func moneyError(err error) (APIError, bool) { return refusal.MoneyError(err) }
func moneyCode(code string) bool            { return refusal.MoneyCode(code) }
func moneyHeaders(err error) http.Header    { return refusal.MoneyHeaders(err) }
func refusedRequest(err error) error        { return refusal.RefusedRequest(err) }
func callerMistake(err error) bool          { return refusal.CallerMistake(err) }
func refusalFor(ctx context.Context, err error) error {
	return refusal.RefusalFor(ServerSideFrom(ctx), err)
}
