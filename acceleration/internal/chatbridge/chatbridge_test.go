package chatbridge_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"

	bridgev1 "github.com/GetStream/protocol/protobuf/bridge/v1"
	"github.com/stretchr/testify/suite"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/GetStream/Vision-Agents/acceleration/internal/chatbridge"
)

// served starts a Server on an in-process listener and returns a connection to it.
func served(t *testing.T, options chatbridge.Options) (*chatbridge.Server, *grpc.ClientConn) {
	t.Helper()
	if options.Logger == nil {
		options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if options.Callers == nil {
		options.Callers = []string{chatShard}
	}
	server := chatbridge.New(options)
	listener := bufconn.Listen(1 << 20)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Stop(context.WithoutCancel(t.Context())) })
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return server, conn
}

// chatShard is the SPIFFE id of the Chat shard the tests call as, the one caller served allows.
const chatShard = "spiffe://getstream.io/chat/us-east4/c1"

// asChat is a call as the load balancer passes it on for a Chat shard.
func asChat(ctx context.Context) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "x-stream-client-spiffe-id", chatShard)
}

// askedApps counts the calls that got as far as asking which app they name. panics makes each
// ask panic, as a bug in a handler would.
type askedApps struct {
	asked  atomic.Int32
	panics bool
}

func (a *askedApps) ChatBridgeApp(int64) (chatbridge.App, error) {
	a.asked.Add(1)
	if a.panics {
		panic("a bug in a handler")
	}
	return chatbridge.App{}, chatbridge.ErrAppNotServed
}

// typingFor is a SendTyping that passes the identity check and asks for app 1.
var typingFor = &bridgev1.SendTypingRequest{AppId: "1", ChannelCid: "agent:c1", UserId: "u1"}

type ServerSuite struct {
	suite.Suite
	server *chatbridge.Server
	bridge bridgev1.ChatBridgeClient
	health healthv1.HealthClient
}

func TestServerSuite(t *testing.T) {
	suite.Run(t, new(ServerSuite))
}

// No store or queue: every call these tests make is answered before Deliver reaches one.
func (s *ServerSuite) SetupTest() {
	var conn *grpc.ClientConn
	s.server, conn = served(s.T(), chatbridge.Options{})
	s.bridge = bridgev1.NewChatBridgeClient(conn)
	s.health = healthv1.NewHealthClient(conn)
}

func (s *ServerSuite) TestACallWithoutASpiffeIDIsUnauthenticated() {
	_, err := s.bridge.Deliver(s.T().Context(), &bridgev1.DeliverRequest{})

	s.Equal(codes.Unauthenticated, status.Code(err))
}

// The load balancer sends the header empty for a certificate it could not tie to an identity.
func (s *ServerSuite) TestACallWithAnEmptySpiffeIDIsUnauthenticated() {
	ctx := metadata.AppendToOutgoingContext(s.T().Context(), "x-stream-client-spiffe-id", "")

	_, err := s.bridge.Deliver(ctx, &bridgev1.DeliverRequest{})
	_, typingErr := s.bridge.SendTyping(ctx, &bridgev1.SendTypingRequest{})

	s.Equal(codes.Unauthenticated, status.Code(err))
	s.Equal(codes.Unauthenticated, status.Code(typingErr))
}

// Catches a caller trusted for sending any identity: the header is plain text that anyone who
// reaches the port can set, and app_id is trusted, so the id must be one of the configured callers.
func (s *ServerSuite) TestACallFromASpiffeIDNotConfiguredIsRefusedBeforeItNamesAnApp() {
	apps := &askedApps{}
	_, conn := served(s.T(), chatbridge.Options{Apps: apps})
	bridge := bridgev1.NewChatBridgeClient(conn)
	ctx := metadata.AppendToOutgoingContext(s.T().Context(), "x-stream-client-spiffe-id", "spiffe://getstream.io/somebody-else")

	_, err := bridge.Deliver(ctx, &bridgev1.DeliverRequest{IdempotencyKey: "m1", AppId: "1", ChannelCid: "agent:c1",
		Event: &bridgev1.DeliverRequest_MessageNew{MessageNew: &bridgev1.MessageNew{MessageId: "m1"}}})
	_, typingErr := bridge.SendTyping(ctx, typingFor)

	s.Equal(codes.PermissionDenied, status.Code(err))
	s.Equal(codes.PermissionDenied, status.Code(typingErr))
	s.Zero(apps.asked.Load(), "a refused call never names an app")
}

// Catches a server that serves with no callers configured: it must refuse every call, so a
// missing setting fails closed.
func (s *ServerSuite) TestAServerWithNoCallersRefusesEveryCall() {
	apps := &askedApps{}
	_, conn := served(s.T(), chatbridge.Options{Apps: apps, Callers: []string{}})

	_, err := bridgev1.NewChatBridgeClient(conn).SendTyping(asChat(s.T().Context()), typingFor)

	s.Equal(codes.PermissionDenied, status.Code(err))
	s.Zero(apps.asked.Load())
}

// Catches a panicking handler that ends the router: the call is answered INTERNAL and the
// server keeps serving.
func (s *ServerSuite) TestACallThatPanicsIsAnsweredInternalAndTheServerServesOn() {
	apps := &askedApps{panics: true}
	_, conn := served(s.T(), chatbridge.Options{Apps: apps})
	bridge := bridgev1.NewChatBridgeClient(conn)

	_, err := bridge.Deliver(asChat(s.T().Context()), &bridgev1.DeliverRequest{IdempotencyKey: "m1", AppId: "1", ChannelCid: "agent:c1",
		Event: &bridgev1.DeliverRequest_MessageNew{MessageNew: &bridgev1.MessageNew{MessageId: "m1"}}})
	_, again := bridge.Deliver(asChat(s.T().Context()), &bridgev1.DeliverRequest{IdempotencyKey: "m2", AppId: "1", ChannelCid: "agent:c1",
		Event: &bridgev1.DeliverRequest_MessageNew{MessageNew: &bridgev1.MessageNew{MessageId: "m2"}}})

	s.Equal(codes.Internal, status.Code(err))
	s.Equal(codes.Internal, status.Code(again), "the server still answers after a panic")
	s.Equal(int32(2), apps.asked.Load())
}

func (s *ServerSuite) TestAUserDeletedWithAChannelIsAnInvalidArgument() {
	_, err := s.bridge.Deliver(asChat(s.T().Context()), &bridgev1.DeliverRequest{
		IdempotencyKey: "1:bridge:user.deleted:u1",
		AppId:          "1",
		ChannelCid:     "agent:c1",
		Event:          &bridgev1.DeliverRequest_UserDeleted{UserDeleted: &bridgev1.UserDeleted{UserId: "u1"}},
	})

	s.Equal(codes.InvalidArgument, status.Code(err))
}

func (s *ServerSuite) TestAChannelEventWithoutAChannelIsAnInvalidArgument() {
	_, err := s.bridge.Deliver(asChat(s.T().Context()), &bridgev1.DeliverRequest{
		IdempotencyKey: "m1",
		AppId:          "1",
		Event:          &bridgev1.DeliverRequest_MessageNew{MessageNew: &bridgev1.MessageNew{MessageId: "m1"}},
	})

	s.Equal(codes.InvalidArgument, status.Code(err))
}

func (s *ServerSuite) TestADeliveryWithoutAnEventIsAnInvalidArgument() {
	_, err := s.bridge.Deliver(asChat(s.T().Context()), &bridgev1.DeliverRequest{
		IdempotencyKey: "m1",
		AppId:          "1",
		ChannelCid:     "agent:c1",
	})

	s.Equal(codes.InvalidArgument, status.Code(err))
}

func (s *ServerSuite) TestTypingFromChatIsAnsweredOK() {
	_, err := s.bridge.SendTyping(asChat(s.T().Context()), &bridgev1.SendTypingRequest{AppId: "1", ChannelCid: "agent:c1", UserId: "u1"})

	s.NoError(err)
}

// The load balancer's health check carries no SPIFFE id, and must still see the router serving.
func (s *ServerSuite) TestTheHealthCheckIsServingWithoutASpiffeIDUntilTheDrain() {
	before, err := s.health.Check(s.T().Context(), &healthv1.HealthCheckRequest{})
	s.Require().NoError(err)

	s.server.Drain()

	after, err := s.health.Check(s.T().Context(), &healthv1.HealthCheckRequest{})
	s.Require().NoError(err)
	s.Equal(healthv1.HealthCheckResponse_SERVING, before.GetStatus())
	s.Equal(healthv1.HealthCheckResponse_NOT_SERVING, after.GetStatus())
}

// Catches a router that shut down while it waited to bind chat.bridge_addr ending as a failure:
// Serve on a server already stopped answers nil, as after a stop while serving.
func (s *ServerSuite) TestServeOnAStoppedServerIsNoFailure() {
	stopped := chatbridge.New(chatbridge.Options{Callers: []string{chatShard}})
	stopped.Stop(s.T().Context())
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)

	s.NoError(stopped.Serve(listener))
}
