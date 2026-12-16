// Package chatbridge serves ChatBridge (protocol's bridge/v1), the gRPC service Chat shards
// call to hand the router staff messages and channel events for bridged channels.
//
// Chat reaches it through a Google load balancer that checks Chat's client certificate and
// passes the call on as plain gRPC (h2c) on a port of its own, adding the caller's SPIFFE id
// as a header. A call is accepted once it is queued, and acted on by the queue's worker.
package chatbridge

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"

	bridgev1 "github.com/GetStream/protocol/protobuf/bridge/v1"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/GetStream/Vision-Agents/acceleration/internal/chatbridge/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// spiffeHeader names the calling Chat shard. The load balancer overwrites whatever the caller
// sends, and sends it empty for a certificate it could not tie to an identity.
const spiffeHeader = "x-stream-client-spiffe-id"

// idleTimeout is how long a connection with no call stays open. The load balancer keeps one
// for 600 s, and Google asks backends to keep theirs longer, so it never reuses a connection
// the router has just closed.
const idleTimeout = 620 * time.Second

// minPing is the shortest ping interval a client may keep without being sent away: Chat pings
// every 5 minutes, also with no call open.
const minPing = time.Minute

// maxRequest bounds a DeliverRequest, which carries text and attachment URLs, never files.
const maxRequest = 1 << 20

// ErrAppNotServed is an app this router does not act in, which a call is IGNORED for.
var ErrAppNotServed = errors.New("chatbridge: the app is not served by this router")

// deliveries counts Deliver calls by the Chat shard that made them and how they ended. Callers
// are the fleet's Chat shards, so the series stay few.
var deliveries = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "chat_bridge_deliveries_total",
	Help: "ChatBridge Deliver calls, by the caller's SPIFFE id and outcome (accepted, duplicate, ignored, or the gRPC code).",
}, []string{"spiffe_id", "outcome"})

// App is the Stream app a call named, as the router serves it.
type App struct {
	ID int64
	// Customer is the app's customer, empty for the deployment's own app.
	Customer string
	// Deployment is the deployment's own app.
	Deployment bool
}

// Apps tells which app a call names. It answers ErrAppNotServed for an app the router does not
// act in, and any other error for one it cannot tell yet.
type Apps interface {
	ChatBridgeApp(app int64) (App, error)
}

// Threads finds the thread channel linked to an external thread (store.ChannelThreads).
type Threads interface {
	Get(ctx context.Context, channelID string) (store.ChannelThread, error)
}

// Seen records the deliveries acted on (store.DeliveriesSeen).
type Seen interface {
	First(ctx context.Context, scope, key string) (bool, error)
	Forget(ctx context.Context, scope, key string) error
}

// Options are what a Server needs.
type Options struct {
	Apps    Apps
	Threads Threads
	Seen    Seen
	Tasks   tasks.Manager
	Logger  *slog.Logger
}

// Server serves ChatBridge and the gRPC health service on one gRPC server.
type Server struct {
	bridgev1.UnimplementedChatBridgeServer
	options Options
	grpc    *grpc.Server
	health  *health.Server
}

// New builds the server. Serve starts it.
func New(options Options) *Server {
	s := &Server{options: options, health: health.NewServer()}
	s.grpc = grpc.NewServer(
		grpc.MaxRecvMsgSize(maxRequest),
		grpc.KeepaliveParams(keepalive.ServerParameters{MaxConnectionIdle: idleTimeout}),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: minPing, PermitWithoutStream: true}),
		grpc.ChainUnaryInterceptor(s.authenticate),
	)
	bridgev1.RegisterChatBridgeServer(s.grpc, s)
	healthv1.RegisterHealthServer(s.grpc, s.health)
	return s
}

// Serve answers calls on listener until Stop.
func (s *Server) Serve(listener net.Listener) error {
	return s.grpc.Serve(listener)
}

// Drain reports the server NOT_SERVING, so the load balancer sends new calls to other routers
// while the ones open here finish.
func (s *Server) Drain() {
	s.health.Shutdown()
}

// Stop waits for the open calls until ctx ends, then closes every connection.
func (s *Server) Stop(ctx context.Context) {
	s.health.Shutdown()
	stopped := make(chan struct{})
	go func() {
		s.grpc.GracefulStop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-ctx.Done():
		s.grpc.Stop()
		<-stopped
	}
}

type callerKey struct{}

// caller is the SPIFFE id of the Chat shard that made the call.
func caller(ctx context.Context) string {
	id, _ := ctx.Value(callerKey{}).(string)
	return id
}

// authenticate refuses a ChatBridge call without a SPIFFE id. The health service answers the
// load balancer's own checks, which carry none.
func (s *Server) authenticate(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if strings.HasPrefix(info.FullMethod, "/"+healthv1.Health_ServiceDesc.ServiceName+"/") {
		return handler(ctx, req)
	}
	md, _ := metadata.FromIncomingContext(ctx)
	ids := md.Get(spiffeHeader)
	if len(ids) == 0 || ids[0] == "" {
		s.options.Logger.WarnContext(ctx, "refused a ChatBridge call without a SPIFFE id", "method", info.FullMethod)
		return nil, status.Error(codes.Unauthenticated, "the call has no client identity")
	}
	s.options.Logger.DebugContext(ctx, "ChatBridge call", "method", info.FullMethod, "spiffe_id", ids[0])
	return handler(context.WithValue(ctx, callerKey{}, ids[0]), req)
}

// Deliver answers STATUS_ACCEPTED once the event is queued, STATUS_DUPLICATE for a key seen in
// the last 3 days and STATUS_IGNORED for an app or channel the router does not bridge. A call it
// could not act on now is UNAVAILABLE, which Chat retries.
func (s *Server) Deliver(ctx context.Context, req *bridgev1.DeliverRequest) (*bridgev1.DeliverResponse, error) {
	answer, err := s.deliver(ctx, req)
	outcome := status.Code(err).String()
	if err == nil {
		outcome = strings.ToLower(strings.TrimPrefix(answer.String(), "STATUS_"))
	}
	deliveries.WithLabelValues(caller(ctx), outcome).Inc()
	if err != nil {
		return nil, err
	}
	return &bridgev1.DeliverResponse{Status: answer}, nil
}

func (s *Server) deliver(ctx context.Context, req *bridgev1.DeliverRequest) (bridgev1.DeliverResponse_Status, error) {
	appID, err := validDelivery(req)
	if err != nil {
		return 0, err
	}
	app, err := s.options.Apps.ChatBridgeApp(appID)
	if errors.Is(err, ErrAppNotServed) {
		return bridgev1.DeliverResponse_STATUS_IGNORED, nil
	}
	if err != nil {
		s.options.Logger.WarnContext(ctx, "could not tell the app of a ChatBridge delivery", "app_id", appID, "error", err)
		return 0, status.Error(codes.Unavailable, "the router cannot take the event now: try again later")
	}
	if req.GetUserDeleted() == nil {
		bridged, err := s.bridged(ctx, app, req.GetChannelCid())
		if err != nil {
			s.options.Logger.ErrorContext(ctx, "could not find the thread of a ChatBridge delivery", "app_id", appID, "error", err)
			return 0, status.Error(codes.Unavailable, "the router cannot take the event now: try again later")
		}
		if !bridged {
			return bridgev1.DeliverResponse_STATUS_IGNORED, nil
		}
	}
	// TODO(CHA-7963): IGNORE a frozen or deleted channel, and a MessageNew whose MessageDeleted came first.

	// The event is not checked for staleness: the contract promises Chat that a retry inside
	// the 3-day dedupe window is still handled, however old its occurred_at_ms.
	key := strconv.FormatInt(appID, 10) + ":" + req.GetIdempotencyKey()
	first, err := s.options.Seen.First(ctx, store.DeliveryScopeChatBridge, key)
	if err != nil {
		s.options.Logger.ErrorContext(ctx, "could not record a ChatBridge delivery", "app_id", appID, "error", err)
		return 0, status.Error(codes.Unavailable, "the router cannot take the event now: try again later")
	}
	if !first {
		return bridgev1.DeliverResponse_STATUS_DUPLICATE, nil
	}
	if err := s.queue(ctx, app, key, req); err != nil {
		// The key is forgotten so Chat's retry of the event is taken, not answered DUPLICATE.
		if err := s.options.Seen.Forget(context.WithoutCancel(ctx), store.DeliveryScopeChatBridge, key); err != nil {
			s.options.Logger.ErrorContext(ctx, "could not forget a ChatBridge delivery; its retry is dropped as a duplicate", "app_id", appID, "error", err)
		}
		s.options.Logger.ErrorContext(ctx, "could not queue a ChatBridge delivery", "app_id", appID, "error", err)
		return 0, status.Error(codes.Unavailable, "the router cannot queue the event now: try again later")
	}
	return bridgev1.DeliverResponse_STATUS_ACCEPTED, nil
}

// queue publishes the delivery once per key: a task already queued under it is the same event.
func (s *Server) queue(ctx context.Context, app App, key string, req *bridgev1.DeliverRequest) error {
	payload, err := proto.Marshal(req)
	if err != nil {
		return stack.Wrap(err)
	}
	_, err = s.options.Tasks.Publish(ctx, chatbridgetasks.Deliver{
		StreamAppPK: app.ID,
		CustomerID:  app.Customer,
		Deployment:  app.Deployment,
		Caller:      caller(ctx),
		Request:     payload,
	}, tasks.WithTaskID("chatbridge:"+key))
	if err == nil || errors.Is(err, tasks.ErrTaskIDConflict) {
		return nil
	}
	return stack.Wrap(err)
}

// bridged reports whether a channel is a thread channel of app that an external thread is
// linked to.
func (s *Server) bridged(ctx context.Context, app App, cid string) (bool, error) {
	channelType, channelID, _ := strings.Cut(cid, ":")
	if channelType != streamapp.AgentChannelType || channelID == "" {
		return false, nil
	}
	thread, err := s.options.Threads.Get(ctx, channelID)
	if errors.Is(err, store.ErrNoChannelThread) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// A thread stored with no app is in the deployment's own.
	return thread.StreamAppPK == app.ID || (thread.StreamAppPK == 0 && app.Deployment), nil
}

// validDelivery returns the app a DeliverRequest names, or INVALID_ARGUMENT for one the proto
// does not allow.
func validDelivery(req *bridgev1.DeliverRequest) (int64, error) {
	if req.GetIdempotencyKey() == "" {
		return 0, status.Error(codes.InvalidArgument, "idempotency_key is required")
	}
	appID, err := strconv.ParseInt(req.GetAppId(), 10, 64)
	if err != nil || appID <= 0 {
		return 0, status.Error(codes.InvalidArgument, "app_id must be a positive integer")
	}
	if req.GetEvent() == nil {
		return 0, status.Error(codes.InvalidArgument, "the event is required")
	}
	if req.GetUserDeleted() != nil {
		if req.GetChannelCid() != "" {
			return 0, status.Error(codes.InvalidArgument, "channel_cid must be empty for user_deleted")
		}
		return appID, nil
	}
	if req.GetChannelCid() == "" {
		return 0, status.Error(codes.InvalidArgument, "channel_cid is required")
	}
	return appID, nil
}

// SendTyping is best effort: nothing is stored or retried, and it answers OK whatever happens.
func (s *Server) SendTyping(_ context.Context, _ *bridgev1.SendTypingRequest) (*bridgev1.SendTypingResponse, error) {
	// TODO(CHA-7963): send the typing indicator to the provider, and count a failure in a metric.
	return &bridgev1.SendTypingResponse{}, nil
}

// errNotHandled is a delivery queued before anything acts on it.
var errNotHandled = errors.New("chatbridge: nothing acts on ChatBridge deliveries yet")

// Unhandled is the task handler until deliveries are acted on: it fails each one permanently,
// so asynq keeps it archived rather than acknowledging an event nothing did.
type Unhandled struct{}

// HandleChatBridgeDelivery implements chatbridgetasks.Handler.
func (Unhandled) HandleChatBridgeDelivery(context.Context, chatbridgetasks.Deliver) error {
	// TODO(CHA-7963): act on the event: send it to the provider and write the outcome onto the Chat message.
	return tasks.SkipRetry(errNotHandled)
}
