package callapp

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

// DefaultCallType is what a call is joined as when nothing said otherwise. It matches the
// session default, which is what created the call in the first place.
const DefaultCallType = "agent"

// App is the Stream app a live call is in, which a human transferred into it has to be
// routed in too: the running session's, then the app its lines were made in, then the
// customer's own.
func App(ctx context.Context, sessions *session.Manager, st *store.Store, stream *streamapp.Clients, appID, callType, callID string) (int64, error) {
	if callType == "" {
		callType = DefaultCallType
	}
	if sessions != nil {
		for _, running := range sessions.List(session.Owner{CustomerID: appID, Kind: auth.KindServer}) {
			if spec := running.Spec(); spec.CallID == callID && spec.CallType == callType {
				return spec.StreamApp, nil
			}
		}
	}
	return PinApp(ctx, st, stream, appID, callType, callID)
}

// PinApp is the Stream app a call no session is running in is in: the app its lines were
// made in, else the customer's own. It is the app the session manager acts in for a new
// session joining the call.
func PinApp(ctx context.Context, st *store.Store, stream *streamapp.Clients, appID, callType, callID string) (int64, error) {
	if st != nil {
		pin, found, err := st.CallResources.Pin(ctx, appID, callType, callID)
		if err != nil || found {
			return pin, err
		}
	}
	if stream == nil {
		return 0, nil
	}
	return stream.Pin(ctx, appID)
}

// RefuseOutside refuses a call that App places in another Stream app than acting,
// or any call when acting is not the customer's own app.
func RefuseOutside(ctx context.Context, sessions *session.Manager, st *store.Store, stream *streamapp.Clients, appID, callType, callID string, acting int64) error {
	app, err := App(ctx, sessions, st, stream, appID, callType, callID)
	if err != nil {
		return err
	}
	if app != acting {
		return apierr.ErrCallInAnotherApp
	}
	if !stream.OwnsApp(appID, acting) {
		return apierr.ErrCallInSharedApp
	}
	return nil
}
