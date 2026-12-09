package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	apirouting "github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/memory"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

var (
	errNoMemory = apierr.ErrNoMemory
	// errMemoryUnavailable names no vendor: which store a deployment uses, and what it said,
	// are for the log.
	errMemoryUnavailable = APIError{Type: ErrorTypeUnavailable, Code: codeMemoryUnavailable,
		Message: "What was remembered could not be removed right now. Try again later."}
	errSessionKept = APIError{Type: ErrorTypeUnavailable, Code: codeMemoryUnavailable,
		Message: "The session was not deleted: what it remembered could not be removed right now. Try again later."}
	errMemoryUnread = APIError{Type: ErrorTypeUnavailable, Code: codeMemoryUnavailable,
		Message: "What was remembered could not be read right now. Try again later."}
	// errOthersMemories refuses a device a user's memories other than its own signed-in user's.
	// A guest is refused its own too: memories are kept by user id alone, so a guest of a
	// signed-in user's id would read that user's.
	errOthersMemories = invalidRequest("a device lists only the memories of the signed-in user its token names; " +
		"another user's, or a guest's, are listed with a server-side token")
	errWildcardUser    = invalidRequest(`a user id with "*" in it names every user to the memory store, so memories cannot be kept under it`)
	errBadMemoryCursor = invalidRequest("the cursor is not one a memory list handed out")
)

// memoryPageSize is how many memories a page holds when the caller names no limit.
const memoryPageSize = 50

// maxMemoryPageSize is the largest page a list reads, the limit's maximum.
const maxMemoryPageSize = 200

type truncateMemoriesRequest struct {
	UserID string `path:"user_id" minLength:"1" doc:"The memory user id sessions were opened with, memory.user_id on a session."`
}

type deleteSessionMemoriesRequest struct {
	ID string `path:"id" doc:"The session whose memories to delete."`
}

type listUserMemoriesRequest struct {
	UserID string `path:"user_id" minLength:"1" doc:"The memory user id sessions were opened with, memory.user_id on a session."`
	Limit  int    `query:"limit" minimum:"1" maximum:"200" doc:"Up to 200. Omitted is 50."`
	Cursor string `query:"cursor" doc:"The next_cursor of the previous page. Omitted is the first page."`
}

type listSessionMemoriesRequest struct {
	ID     string `path:"id" doc:"The session whose memories to list."`
	Limit  int    `query:"limit" minimum:"1" maximum:"200" doc:"Up to 200. Omitted is 50."`
	Cursor string `query:"cursor" doc:"The next_cursor of the previous page. Omitted is the first page."`
}

// UserMemory is one fact an agent remembers about a user.
type UserMemory struct {
	Id        string    `json:"id" doc:"The memory store's id for it."`
	Text      string    `json:"text" doc:"The fact as the memory store keeps it, usually a rewrite of what was said rather than the words themselves."`
	UserId    string    `json:"user_id" doc:"Who it is about: the memory user id of the session that learned it."`
	SessionId *string   `json:"session_id,omitempty" doc:"The session it was learned in. Absent for one the memory store keeps under no session, such as a guest's memory moved to the account that claimed it."`
	AgentId   *string   `json:"agent_id,omitempty" doc:"The agent config that learned it, or the agent id of a session that named no config."`
	CreatedAt time.Time `json:"created_at" doc:"When it was learned."`
	UpdatedAt time.Time `json:"updated_at" doc:"When the memory store last rewrote it, as it does when a later conversation corrects it."`
}

// MemoryPage is a page of memories, in the memory store's order.
type MemoryPage struct {
	Items      []UserMemory `json:"items" nullable:"false"`
	HasMore    bool         `json:"has_more"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

type memoryPageResponse struct{ Body MemoryPage }

// memoriesDeletedResponse is a delete's 204, with how many memories it removed in a header.
// The count is not a body: SDKs already released accept only an empty 204 from both deletes.
type memoriesDeletedResponse struct {
	Deleted int `header:"X-Deleted-Count" doc:"How many memories were deleted. 0 when nothing was remembered."`
}

// memoryCursor is the page a cursor goes on from, and the size of its pages: the memory store
// pages by number, so a page of another size would start somewhere else.
type memoryCursor struct {
	Page int `json:"p"`
	Size int `json:"s"`
}

func (s *Server) registerMemories(route *apirouting.Router) {
	route.Delete("/agents/users/{user_id}/memories", apirouting.LegacyHumaController(huma.Operation{
		OperationID:   "truncateMemories",
		Summary:       "Delete everything remembered about one user",
		DefaultStatus: http.StatusNoContent,
		Description: "Deletes every memory about the user, whichever session and agent learned " +
			"it and whatever memory filter it was written under. Only the calling app's " +
			"memories are deleted, and a user nothing is known about is not an error.\n\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an " +
			"end user's device.",
		Responses: map[string]*huma.Response{"204": {Description: "The memories are deleted"}},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusServiceUnavailable},
	}, s.truncateMemories))
	route.Delete("/agents/sessions/{id}/memories", apirouting.LegacyHumaController(huma.Operation{
		OperationID:   "deleteSessionMemories",
		Summary:       "Delete what one session remembered",
		DefaultStatus: http.StatusNoContent,
		Description: "Deletes every memory learned in the session, running or ended, and " +
			"leaves the rest of the user's memories alone. Ending a session keeps its " +
			"memories, so the next conversation knows what this one established; this is " +
			"how to take them back.\n\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an " +
			"end user's device.",
		Responses: map[string]*huma.Response{"204": {Description: "The memories are deleted"}},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusServiceUnavailable},
	}, s.deleteSessionMemories))
	route.Get("/agents/users/{user_id}/memories", apirouting.LegacyHumaController(huma.Operation{
		OperationID: "listUserMemories",
		Summary:     "What is remembered about one user",
		Description: "Lists the memories about the user, whichever session and agent learned " +
			"them and whatever memory filter they were written under, with when each was " +
			"learned. Only the calling app's memories are listed. A memory is listed once the " +
			"memory store has extracted it, which can take a few seconds after the turn it " +
			"came from.\n\n" +
			"A device lists only its own signed-in user's memories; a guest's are listed with " +
			"a server-side token.",
		Responses: map[string]*huma.Response{"200": {Description: "A page of memories"}},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusServiceUnavailable},
		Extensions: map[string]any{clientAccessibleExtension: true},
	}, s.listUserMemories))
	route.Get("/agents/sessions/{id}/memories", apirouting.LegacyHumaController(huma.Operation{
		OperationID: "listSessionMemories",
		Summary:     "What one session taught the memory store",
		Description: "Lists the memories learned in the session, running or ended, with when " +
			"each was learned. A device reaches only its own sessions, and lists only the " +
			"memories about its own user.",
		Responses: map[string]*huma.Response{"200": {Description: "A page of memories"}},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusServiceUnavailable},
		Extensions: map[string]any{clientAccessibleExtension: true},
	}, s.listSessionMemories))
}

// truncateMemories deletes everything the calling app remembers about one user.
func (s *Server) truncateMemories(ctx context.Context, request *truncateMemoriesRequest) (*memoriesDeletedResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if s.sessions == nil {
		return nil, errNoMemory
	}
	if strings.Contains(request.UserID, memory.Wildcard) {
		return nil, errWildcardUser
	}
	deleted, err := s.sessions.TruncateMemories(ctx, customerID, request.UserID)
	if err != nil {
		return nil, memoryFailure(ctx, err, errMemoryUnavailable)
	}
	return &memoriesDeletedResponse{Deleted: deleted}, nil
}

// deleteSessionMemories deletes what one of the caller's sessions learned.
func (s *Server) deleteSessionMemories(ctx context.Context, request *deleteSessionMemoriesRequest) (*memoriesDeletedResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if _, failure := s.storedOrLiveSession(ctx, request.ID); failure != nil {
		return nil, failure
	}
	deleted, err := s.sessions.ForgetSession(ctx, customerID, request.ID)
	if err != nil {
		return nil, memoryFailure(ctx, err, errMemoryUnavailable)
	}
	return &memoriesDeletedResponse{Deleted: deleted}, nil
}

// listUserMemories lists what the calling app remembers about one user: any user's for a
// backend, and only the signed-in user's own for a device.
func (s *Server) listUserMemories(ctx context.Context, request *listUserMemoriesRequest) (*memoryPageResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if kind := KindFrom(ctx); !kind.IsServer() &&
		(kind != auth.KindAuthenticated || request.UserID != CallerFrom(ctx).UserID) {
		return nil, errOthersMemories
	}
	if strings.Contains(request.UserID, memory.Wildcard) {
		return nil, errWildcardUser
	}
	return s.listMemories(ctx, customerID, memory.Of{UserID: request.UserID}, request.Limit, request.Cursor)
}

// listSessionMemories lists what one of the caller's sessions learned. A device is given only
// the memories about its own user: a session a backend opened for the user may have been
// opened with another memory user id.
func (s *Server) listSessionMemories(ctx context.Context, request *listSessionMemoriesRequest) (*memoryPageResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if _, failure := s.storedOrLiveSession(ctx, request.ID); failure != nil {
		return nil, failure
	}
	of := memory.Of{RunID: request.ID}
	if !KindFrom(ctx).IsServer() {
		of.UserID = CallerFrom(ctx).UserID
		// Why: an anonymous caller that named nobody reaches its own session by its id, and a
		// filter with no user in it would list every user's memories of the session.
		if of.UserID == "" {
			return &memoryPageResponse{Body: MemoryPage{Items: []UserMemory{}}}, nil
		}
		// An anonymous caller names itself, so it may name every user.
		if strings.Contains(of.UserID, memory.Wildcard) {
			return nil, errWildcardUser
		}
	}
	return s.listMemories(ctx, customerID, of, request.Limit, request.Cursor)
}

// listMemories reads the page of of's memories the cursor names.
func (s *Server) listMemories(ctx context.Context, customerID string, of memory.Of, limit int, cursor string) (*memoryPageResponse, error) {
	if s.sessions == nil {
		return nil, errNoMemory
	}
	position, err := decodeCursor[memoryCursor](&cursor)
	if err != nil {
		return nil, invalidRequest(err.Error())
	}
	page := memory.Page{Number: 1, Size: memoryPageSize}
	if limit > 0 {
		page.Size = limit
	}
	if position != nil {
		if limit > 0 && limit != position.Size {
			return nil, invalidRequest("limit must be the one the cursor was handed out with, or omitted")
		}
		// Why: a cursor is base64 JSON a caller can write, and a page the memory store clamps
		// would be followed by a next cursor that pages from somewhere else.
		if position.Page < 1 || position.Size < 1 || position.Size > maxMemoryPageSize {
			return nil, errBadMemoryCursor
		}
		page = memory.Page{Number: position.Page, Size: position.Size}
	}
	listed, err := s.sessions.ListMemories(ctx, customerID, of, page)
	if err != nil {
		return nil, memoryFailure(ctx, err, errMemoryUnread)
	}
	rendered := MemoryPage{Items: make([]UserMemory, 0, len(listed.Memories)), HasMore: listed.More}
	for _, kept := range listed.Memories {
		rendered.Items = append(rendered.Items, UserMemory{
			Id: kept.ID, Text: kept.Text, UserId: kept.UserID,
			SessionId: optional(kept.RunID), AgentId: optional(kept.AgentID),
			CreatedAt: kept.CreatedAt, UpdatedAt: kept.UpdatedAt,
		})
	}
	if listed.More {
		rendered.NextCursor = encodeCursor(memoryCursor{Page: page.Number + 1, Size: page.Size})
	}
	return &memoryPageResponse{Body: rendered}, nil
}

// memoryFailure is a 400 for a deployment with no memory, unavailable for a memory store
// that failed, and the error itself otherwise.
//
// The store's failure is answered without its words and left for the request log, which
// logs only the error an operation's answer was made from, not one it returned.
func memoryFailure(ctx context.Context, err error, unavailable APIError) error {
	switch {
	case errors.Is(err, session.ErrNoMemory):
		return errNoMemory
	case errors.Is(err, session.ErrMemoryFailed):
		recordFailure(ctx, err, stack.Trace(err))
		return unavailable
	}
	return stack.Wrap(err)
}
